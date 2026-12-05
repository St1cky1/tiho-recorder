package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"

	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/testenv"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/rabbitmq"
)

func newRecordings(t *testing.T, store *pgrepo.Recordings) *usecase.Recordings {
	t.Helper()
	objects, _ := testenv.S3(t)
	return usecase.NewRecordings(store, objects, usecase.RecordingsConfig{
		Limits:       domain.UploadLimits{MaxBytes: 10 << 20, MaxDurationSeconds: 2700},
		ModelPresets: []string{"fast", "smart"},
		UploadTTL:    24 * time.Hour,
		PartURLTTL:   time.Hour,
		GetURLTTL:    5 * time.Minute,
	}, nil)
}

func putPart(t *testing.T, url string, body []byte) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, url, bytes.NewReader(body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("PUT part: HTTP %d", res.StatusCode)
	}
}

func TestUploadHTTPFlow(t *testing.T) {
	pool := testenv.Postgres(t)
	c := newAPIWith(t, domain.RegistrationClosed, pool, newRecordings(t, pgrepo.NewRecordings(pool)))
	auth := bearer(c.adminToken())
	data := bytes.Repeat([]byte("тихо"), 4000)
	const filename = "Секретная планёрка.m4a" // имя файла не должно попасть в логи
	body := map[string]any{"filename": filename, "content_type": "audio/mp4", "bytes": len(data), "source": "app_recording"}

	if r := c.do("POST", "/api/v1/uploads", body, auth); r.status != http.StatusBadRequest {
		t.Errorf("without Idempotency-Key: %d %s", r.status, r.raw)
	}
	withKey := map[string]string{"Authorization": auth["Authorization"], "Idempotency-Key": uuid.NewString()}
	for name, tc := range map[string]struct {
		body map[string]any
		want int
		code string
	}{
		"not audio": {map[string]any{"filename": "a.txt", "content_type": "text/plain", "bytes": 10}, http.StatusUnsupportedMediaType, "unsupported_media"},
		"too large": {map[string]any{"filename": "a.m4a", "content_type": "audio/mp4", "bytes": 11 << 20}, http.StatusRequestEntityTooLarge, "file_too_large"},
	} {
		h := map[string]string{"Authorization": auth["Authorization"], "Idempotency-Key": uuid.NewString()}
		if r := c.do("POST", "/api/v1/uploads", tc.body, h); r.status != tc.want || r.errCode() != tc.code {
			t.Errorf("%s: %d %s", name, r.status, r.raw)
		}
	}

	r := c.do("POST", "/api/v1/uploads", body, withKey)
	if r.status != http.StatusCreated {
		t.Fatalf("create upload: %d %s", r.status, r.raw)
	}
	uploadID := r.body["id"].(string)
	parts := r.body["parts"].([]any)
	if len(parts) != 1 || r.body["status"] != "open" || r.body["recording"] != nil {
		t.Fatalf("upload = %s", r.raw)
	}
	putPart(t, parts[0].(map[string]any)["url"].(string), data)

	if r := c.do("GET", "/api/v1/uploads/"+uploadID, nil, auth); r.status != http.StatusOK ||
		!r.body["parts"].([]any)[0].(map[string]any)["uploaded"].(bool) {
		t.Fatalf("get upload: %d %s", r.status, r.raw)
	}
	r = c.do("POST", "/api/v1/uploads/"+uploadID+"/complete", nil, auth)
	if r.status != http.StatusCreated {
		t.Fatalf("complete: %d %s", r.status, r.raw)
	}
	rec := r.body["recording"].(map[string]any)
	recID := rec["id"].(string)
	if rec["status"] != "queued" || rec["title"] != "Секретная планёрка" || rec["source"] != "app_recording" || r.body["parts"] != nil {
		t.Fatalf("completed upload = %s", r.raw)
	}
	if r := c.do("POST", "/api/v1/uploads/"+uploadID+"/complete", nil, auth); r.status != http.StatusOK {
		t.Errorf("repeat complete: %d %s", r.status, r.raw)
	}
	if r := c.do("DELETE", "/api/v1/uploads/"+uploadID, nil, auth); r.status != http.StatusConflict || r.errCode() != "upload_closed" {
		t.Errorf("abort completed: %d %s", r.status, r.raw)
	}

	r = c.do("GET", "/api/v1/recordings?limit=10", nil, auth)
	if r.status != http.StatusOK || len(r.body["items"].([]any)) != 1 || r.body["server_time"] == nil {
		t.Fatalf("list: %d %s", r.status, r.raw)
	}
	r = c.do("GET", "/api/v1/recordings/"+recID, nil, auth)
	if r.status != http.StatusOK || r.body["transcript"] != "" || r.body["audio_ready"] != false {
		t.Fatalf("get: %d %s", r.status, r.raw)
	}
	if r := c.do("PATCH", "/api/v1/recordings/"+recID, map[string]any{"favorite": true}, auth); r.status != http.StatusOK || r.body["favorite"] != true {
		t.Errorf("patch: %d %s", r.status, r.raw)
	}

	// Исходник: 302 на подписанный URL в S3, оттуда — ровно загруженные байты.
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, c.srv.URL+"/api/v1/recordings/"+recID+"/original", nil)
	req.Header.Set("Authorization", auth["Authorization"])
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") == "" {
		t.Fatalf("original: %d", res.StatusCode)
	}
	dl, err := http.Get(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(dl.Body)
	_ = dl.Body.Close()
	if !bytes.Equal(got, data) {
		t.Errorf("downloaded %d bytes, want %d", len(got), len(data))
	}

	if r := c.do("DELETE", "/api/v1/recordings/"+recID, nil, auth); r.status != http.StatusConflict || r.errCode() != "not_in_trash" {
		t.Errorf("delete outside trash: %d %s", r.status, r.raw)
	}
	if r := c.do("POST", "/api/v1/recordings/"+recID+"/trash", nil, auth); r.status != http.StatusOK || r.body["status"] != "canceled" {
		t.Errorf("trash: %d %s", r.status, r.raw)
	}
	if r := c.do("POST", "/api/v1/recordings/"+recID+"/trash", nil, auth); r.status != http.StatusConflict || r.errCode() != "invalid_state" {
		t.Errorf("trash twice: %d %s", r.status, r.raw)
	}
	if r := c.do("DELETE", "/api/v1/recordings/"+recID, nil, auth); r.status != http.StatusNoContent {
		t.Errorf("delete: %d %s", r.status, r.raw)
	}
	if r := c.do("GET", "/api/v1/recordings/"+recID, nil, auth); r.status != http.StatusNotFound {
		t.Errorf("get deleted: %d", r.status)
	}

	logs := c.logs.String()
	for _, secret := range []string{"Секретная", "X-Amz-Signature", "planerka"} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs contain %q", secret)
		}
	}
}

func TestOutboxPublishesToRabbitMQ(t *testing.T) {
	pool := testenv.Postgres(t)
	store := pgrepo.NewRecordings(pool)
	recs := newRecordings(t, store)
	url := testenv.RabbitMQ(t)
	ctx := t.Context()

	c := newAPIWith(t, domain.RegistrationClosed, pool, recs)
	auth := bearer(c.adminToken())
	data := []byte("вымышленный звук")
	r := c.do("POST", "/api/v1/uploads", map[string]any{"filename": "a.m4a", "content_type": "audio/mp4", "bytes": len(data)},
		map[string]string{"Authorization": auth["Authorization"], "Idempotency-Key": uuid.NewString()})
	if r.status != http.StatusCreated {
		t.Fatalf("create upload: %d %s", r.status, r.raw)
	}
	putPart(t, r.body["parts"].([]any)[0].(map[string]any)["url"].(string), data)
	r = c.do("POST", "/api/v1/uploads/"+r.body["id"].(string)+"/complete", nil, auth)
	if r.status != http.StatusCreated {
		t.Fatalf("complete: %d %s", r.status, r.raw)
	}
	recID := r.body["recording"].(map[string]any)["id"].(string)

	pub := rabbitmq.NewPublisher(url, "tiho-api")
	t.Cleanup(func() { _ = pub.Close() })
	relay := usecase.NewOutboxRelay(store.Outbox(), pub, nil)
	if n, err := relay.PublishBatch(ctx, 10); n != 1 || err != nil {
		t.Fatalf("publish = %d, %v", n, err)
	}

	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	msg, ok, err := ch.Get(events.STTRequested, true)
	if err != nil || !ok {
		t.Fatalf("get message: ok=%v, %v", ok, err)
	}
	if msg.DeliveryMode != amqp.Persistent || msg.MessageId == "" || msg.ContentType != "application/json" {
		t.Errorf("message props = mode %d, id %q, type %q", msg.DeliveryMode, msg.MessageId, msg.ContentType)
	}
	var payload map[string]any
	if err := json.Unmarshal(msg.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["recording_id"] != recID || payload["version"] != float64(1) {
		t.Errorf("payload = %v", payload)
	}
	// В событии только идентификаторы и ключи: имени файла и содержимого нет.
	for _, k := range []string{"filename", "title", "transcript"} {
		if _, ok := payload[k]; ok {
			t.Errorf("payload has %q", k)
		}
	}
	// Отвергнутое сообщение уходит в очередь мёртвых писем, а не теряется.
	if _, err := ch.QueueDeclarePassive(rabbitmq.DeadLetterQueue(events.STTRequested), true, false, false, false,
		amqp.Table{amqp.QueueTypeArg: amqp.QueueTypeQuorum}); err != nil {
		t.Errorf("dead letter queue: %v", err)
	}
}
