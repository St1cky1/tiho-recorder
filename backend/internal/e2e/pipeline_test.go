// Package e2e_test — сквозной путь записи через все Go-сервисы на настоящей инфраструктуре:
// загрузка по HTTP → outbox → RabbitMQ → pipeline (настоящий ffmpeg, фейковый STT по gRPC) → события →
// api → карточка, поиск, плеер, удаление. Аудио синтетическое (тон), тексты вымышленные.
package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/consumer"
	httpadapter "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http"
	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/testenv"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	pipeconsumer "github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/consumer"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/ffmpeg"
	pipes3 "github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/s3"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/stt"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/stt/stttest"
	pipeusecase "github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/rabbitmq"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type system struct {
	t     *testing.T
	api   *httptest.Server
	token string
	logs  *syncBuffer
}

// start поднимает api (HTTP, relay, потребители) и pipeline поверх общей инфраструктуры.
func start(t *testing.T, sttAddr string) *system {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("ffmpeg is required in CI")
		}
		t.Skip("ffmpeg not installed")
	}
	pool := testenv.Postgres(t)
	objects, s3cfg := testenv.S3(t)
	amqpURL := testenv.RabbitMQ(t)
	logs := &syncBuffer{}
	log := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	t.Cleanup(func() { cancel(); wg.Wait() })

	accounts, err := usecase.NewAccounts(pgrepo.New(pool), usecase.AccountsConfig{
		RegistrationMode: domain.RegistrationClosed, SessionTTL: time.Hour, DefaultTimezone: "Europe/Berlin",
		DefaultLocale: "ru", ModelPresets: []string{"fast"}, Pepper: []byte("test-pepper-0123456789abcdef0123456789"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := pgrepo.NewRecordings(pool)
	recordings := usecase.NewRecordings(store, objects, usecase.RecordingsConfig{
		Limits:       domain.UploadLimits{MaxBytes: 10 << 20, MaxDurationSeconds: 60},
		ModelPresets: []string{"fast"}, UploadTTL: time.Hour, PartURLTTL: time.Hour, GetURLTTL: time.Minute,
	}, nil)
	srv := httptest.NewServer(httpadapter.NewRouter(httpadapter.Options{
		Log: log, System: usecase.NewSystem(pool, domain.RegistrationClosed, usecase.Limits{MaxUploadBytes: 1, MaxDurationSeconds: 1}),
		Accounts: accounts, Recordings: recordings, AllowedHosts: []string{"127.0.0.1"},
		RequestTimeout: 10 * time.Second, MaxBodyBytes: 1 << 16, CookieSecure: true,
	}))
	t.Cleanup(srv.Close)

	apiPub := rabbitmq.NewPublisher(amqpURL, "tiho-api")
	t.Cleanup(func() { _ = apiPub.Close() })
	relay := usecase.NewOutboxRelay(store.Outbox(), apiPub, nil)
	wg.Go(func() {
		for ctx.Err() == nil {
			_, _ = relay.PublishBatch(ctx, 100)
			select {
			case <-ctx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
	})
	processing := usecase.NewProcessing(store, objects, nil)
	for queue, h := range consumer.Handlers(processing) {
		c := rabbitmq.NewConsumer(rabbitmq.ConsumerConfig{URL: amqpURL, App: "tiho-api", Queue: queue, Prefetch: 4, MaxAttempts: 3, Log: log})
		wg.Go(func() { c.Run(ctx, h) })
	}

	recognizer, err := stt.New(sttAddr, "ru")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = recognizer.Close() })
	pipePub := rabbitmq.NewPublisher(amqpURL, "tiho-pipeline")
	t.Cleanup(func() { _ = pipePub.Close() })
	writer := pipes3.New(s3cfg)
	transcriber := pipeusecase.NewTranscriber(writer, ffmpeg.FFmpeg{}, recognizer, pipePub, pipeusecase.TranscriberConfig{
		MaxDurationSeconds: 60, WorkDir: t.TempDir(), ProgressEvery: 10 * time.Millisecond,
	}, log, nil)
	pc := rabbitmq.NewConsumer(rabbitmq.ConsumerConfig{URL: amqpURL, App: "tiho-pipeline", Queue: events.STTRequested, Prefetch: 1, MaxAttempts: 2, Log: log})
	wg.Go(func() { pc.Run(ctx, pipeconsumer.STTRequested(transcriber)) })

	role := "admin"
	_, code, err := accounts.CreateUser(t.Context(), usecase.SystemAdmin, "Админ", &role)
	if err != nil {
		t.Fatal(err)
	}
	s := &system{t: t, api: srv, logs: logs}
	r := s.do("POST", "/api/v1/auth/sessions", map[string]any{"code": code.Code, "client": "native"}, nil)
	if r.status != http.StatusCreated {
		t.Fatalf("login: %d %s", r.status, r.raw)
	}
	s.token = r.body["token"].(string)
	return s
}

type resp struct {
	status int
	header http.Header
	body   map[string]any
	raw    []byte
}

func (s *system) do(method, path string, body any, hdr map[string]string) resp {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(s.t.Context(), method, s.api.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := s.api.Client().Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	r := resp{status: res.StatusCode, header: res.Header, raw: raw}
	_ = json.Unmarshal(raw, &r.body)
	return r
}

// upload проходит путь приложения: создать загрузку, отправить части в S3, завершить.
func (s *system) upload(name string, data []byte) string {
	s.t.Helper()
	r := s.do("POST", "/api/v1/uploads", map[string]any{
		"filename": name, "content_type": "audio/mp4", "bytes": len(data), "source": "import",
	}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if r.status != http.StatusCreated {
		s.t.Fatalf("create upload: %d %s", r.status, r.raw)
	}
	ps := int(r.body["part_size"].(float64))
	for _, p := range r.body["parts"].([]any) {
		part := p.(map[string]any)
		n := int(part["number"].(float64))
		req, _ := http.NewRequestWithContext(s.t.Context(), http.MethodPut, part["url"].(string), bytes.NewReader(data[(n-1)*ps:min(n*ps, len(data))]))
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			s.t.Fatalf("PUT part: %v %v", res, err)
		}
		_ = res.Body.Close()
	}
	r = s.do("POST", "/api/v1/uploads/"+r.body["id"].(string)+"/complete", nil, nil)
	if r.status != http.StatusCreated {
		s.t.Fatalf("complete: %d %s", r.status, r.raw)
	}
	return r.body["recording"].(map[string]any)["id"].(string)
}

// waitStatus ждёт, пока запись выйдет из обработки, и возвращает карточку.
func (s *system) waitStatus(id string, want string) resp {
	s.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		r := s.do("GET", "/api/v1/recordings/"+id, nil, nil)
		st, _ := r.body["status"].(string)
		if st == want {
			return r
		}
		if st == "ready" || st == "error" || time.Now().After(deadline) {
			s.t.Fatalf("status %q, want %q: %s\nlogs:\n%s", st, want, r.raw, s.logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func tone(t *testing.T, seconds int) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tone.m4a")
	out, err := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi",
		"-i", fmt.Sprintf("sine=frequency=330:sample_rate=44100:duration=%d", seconds), "-c:a", "aac", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRecordingGoesThroughPipeline(t *testing.T) {
	_, sttAddr := stttest.Start(t,
		stttest.Segment{From: 0, To: 0.5, Text: "Нужно купить хлеба к ужину."},
		stttest.Segment{From: 0.5, To: 1, Text: "Позвонить маме в пятницу."},
	)
	s := start(t, sttAddr)
	id := s.upload("Покупки.m4a", tone(t, 3))

	r := s.waitStatus(id, "ready")
	b := r.body
	if b["transcript"] != "Нужно купить хлеба к ужину. Позвонить маме в пятницу." || b["language"] != "ru" || b["audio_ready"] != true {
		t.Fatalf("detail = %s", r.raw)
	}
	if d := b["duration_seconds"].(float64); d < 2.9 || d > 3.2 {
		t.Errorf("duration = %v", d)
	}
	if peaks := b["peaks"].([]any); len(peaks) != 80 {
		t.Errorf("peaks = %d", len(peaks))
	}
	segs := b["segments"].([]any)
	if len(segs) != 2 || segs[1].(map[string]any)["start"].(float64) < 1.4 {
		t.Errorf("segments = %v", segs)
	}

	list := s.do("GET", "/api/v1/recordings?q=хлеб", nil, nil)
	if items := list.body["items"].([]any); len(items) != 1 || items[0].(map[string]any)["audio_ready"] != true {
		t.Errorf("search: %s", list.raw)
	}

	// Плеер: диапазон и файл целиком — AAC в MP4.
	part := s.do("GET", "/api/v1/recordings/"+id+"/audio", nil, map[string]string{"Range": "bytes=0-1"})
	if part.status != http.StatusPartialContent || len(part.raw) != 2 || !strings.HasPrefix(part.header.Get("Content-Range"), "bytes 0-1/") {
		t.Errorf("range: %d %v", part.status, part.header)
	}
	full := s.do("GET", "/api/v1/recordings/"+id+"/audio", nil, nil)
	if full.status != http.StatusOK || full.header.Get("Content-Type") != "audio/mp4" || len(full.raw) < 1000 || string(full.raw[4:8]) != "ftyp" {
		t.Errorf("audio: %d %v %d bytes", full.status, full.header, len(full.raw))
	}
	if r := s.do("GET", "/api/v1/recordings/"+id+"/audio", nil, map[string]string{"Range": "bytes=99999999-"}); r.status != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("bad range: %d", r.status)
	}
	token := s.token
	s.token = ""
	if r := s.do("GET", "/api/v1/recordings/"+id+"/audio", nil, nil); r.status != http.StatusUnauthorized {
		t.Errorf("audio without token: %d", r.status)
	}
	s.token = token

	// В логах ни расшифровки, ни имени файла.
	logs := s.logs.String()
	for _, secret := range []string{"хлеб", "маме", "Покупки"} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs contain %q", secret)
		}
	}
}

func TestBrokenFileFailsAndCanBeDeleted(t *testing.T) {
	_, sttAddr := stttest.Start(t, stttest.Segment{From: 0, To: 1, Text: "не должно понадобиться"})
	s := start(t, sttAddr)
	id := s.upload("Сломанный.m4a", bytes.Repeat([]byte("не аудио "), 500))

	r := s.waitStatus(id, "error")
	errBody := r.body["error"].(map[string]any)
	if errBody["code"] != "audio_unreadable" || r.body["audio_ready"] != false {
		t.Fatalf("detail = %s", r.raw)
	}
	if r := s.do("GET", "/api/v1/recordings/"+id+"/audio", nil, nil); r.status != http.StatusNotFound {
		t.Errorf("audio of a failed recording: %d", r.status)
	}
	if r := s.do("POST", "/api/v1/recordings/"+id+"/trash", nil, nil); r.status != http.StatusOK {
		t.Fatalf("trash: %d %s", r.status, r.raw)
	}
	if r := s.do("DELETE", "/api/v1/recordings/"+id, nil, nil); r.status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", r.status, r.raw)
	}
}
