// Сценарии загрузок и записей на настоящих Postgres и S3 (SeaweedFS). Все данные вымышленные.
package usecase_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	s3store "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/s3"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/testenv"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

type recEnv struct {
	*env
	pool    *pgxpool.Pool
	store   *pgrepo.Recordings
	objects *s3store.Store
	s3cfg   s3store.Config
	r       *usecase.Recordings
}

func newRecEnv(t *testing.T) *recEnv {
	t.Helper()
	pool := testenv.Postgres(t)
	objects, s3cfg := testenv.S3(t)
	clk := &clock{t: time.Now().UTC()}
	a, err := usecase.NewAccounts(pgrepo.New(pool), usecase.AccountsConfig{
		RegistrationMode: domain.RegistrationClosed,
		SessionTTL:       30 * 24 * time.Hour,
		DefaultTimezone:  "Europe/Berlin",
		DefaultLocale:    "ru",
		ModelPresets:     []string{"fast", "smart"},
		Pepper:           []byte("test-pepper-0123456789abcdef0123456789"),
	}, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	store := pgrepo.NewRecordings(pool)
	r := usecase.NewRecordings(store, objects, usecase.RecordingsConfig{
		Limits:       domain.UploadLimits{MaxBytes: 50 << 20, MaxDurationSeconds: 2700},
		ModelPresets: []string{"fast", "smart"},
		UploadTTL:    24 * time.Hour,
		PartURLTTL:   time.Hour,
		GetURLTTL:    5 * time.Minute,
	}, clk.Now)
	return &recEnv{env: &env{a: a, clock: clk, ctx: t.Context()}, pool: pool, store: store, objects: objects, s3cfg: s3cfg, r: r}
}

func (e *recEnv) principal(t *testing.T, name string) domain.Principal {
	t.Helper()
	u, _ := e.user(t, name, "user")
	return domain.Principal{UserID: u.ID}
}

// audio — вымышленный «файл» заданного размера (содержимое не важно: конвейера здесь нет).
func audio(size int, seed byte) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = seed + byte(i%251)
	}
	return b
}

func sum(b []byte) *string {
	s := sha256.Sum256(b)
	h := hex.EncodeToString(s[:])
	return &h
}

func req(name string, data []byte) domain.UploadRequest {
	return domain.UploadRequest{Filename: name, ContentType: "audio/mp4", Bytes: int64(len(data))}
}

// put отправляет часть по подписанному URL, как это делает приложение.
func put(t *testing.T, url string, body []byte) {
	t.Helper()
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, url, bytes.NewReader(body))
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("PUT part: HTTP %d: %s", res.StatusCode, b)
	}
}

func uploadAll(t *testing.T, v usecase.UploadView, data []byte) {
	t.Helper()
	ps := int(v.Upload.PartSize)
	for _, p := range v.Parts {
		end := min(p.Number*ps, len(data))
		put(t, p.URL, data[(p.Number-1)*ps:end])
	}
}

// upload проходит весь путь: начать, загрузить части, завершить.
func (e *recEnv) upload(t *testing.T, p domain.Principal, name string, data []byte) domain.Recording {
	t.Helper()
	v, _, err := e.r.CreateUpload(e.ctx, p, uuid.New(), req(name, data))
	if err != nil {
		t.Fatal(err)
	}
	uploadAll(t, v, data)
	done, _, err := e.r.CompleteUpload(e.ctx, p, v.Upload.ID)
	if err != nil {
		t.Fatal(err)
	}
	return *done.Recording
}

type outboxRow struct {
	Topic   string
	Payload events.STTRequest
}

func (e *recEnv) outbox(t *testing.T) []outboxRow {
	t.Helper()
	rows, err := e.pool.Query(e.ctx, "SELECT topic, payload FROM outbox ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []outboxRow
	for rows.Next() {
		var r outboxRow
		var raw []byte
		if err := rows.Scan(&r.Topic, &raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &r.Payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestUploadFlow(t *testing.T) {
	e := newRecEnv(t)
	p := e.principal(t, "Аня")
	data := audio(domain.MinPartSize+1234, 7) // две части: полная и хвост
	key := uuid.New()
	r := req("Планёрка.m4a", data)
	r.SHA256 = sum(data)

	v, created, err := e.r.CreateUpload(e.ctx, p, key, r)
	if err != nil || !created {
		t.Fatalf("create: %v, created=%v", err, created)
	}
	if v.Status != domain.UploadOpen || len(v.Parts) != 2 || v.Upload.PartSize != domain.MinPartSize {
		t.Fatalf("upload = %+v", v)
	}
	if want := fmt.Sprintf("users/%s/recordings/%s/original", p.UserID, v.Upload.RecordingID); v.Upload.S3Key != want {
		t.Errorf("s3 key = %q, want %q (no filename in key)", v.Upload.S3Key, want)
	}

	// Обрыв после первой части: complete отказывает, GET показывает, что докачать.
	put(t, v.Parts[0].URL, data[:domain.MinPartSize])
	if _, _, err := e.r.CompleteUpload(e.ctx, p, v.Upload.ID); !errors.Is(err, domain.ErrUploadIncomplete) {
		t.Fatalf("complete with missing part: %v", err)
	}
	again, err := e.r.GetUpload(e.ctx, p, v.Upload.ID)
	if err != nil || !again.Parts[0].Uploaded || again.Parts[1].Uploaded {
		t.Fatalf("resume state = %+v, %v", again.Parts, err)
	}
	// Повтор POST с тем же ключом — та же загрузка, а не новая.
	same, created, err := e.r.CreateUpload(e.ctx, p, key, r)
	if err != nil || created || same.Upload.ID != v.Upload.ID {
		t.Fatalf("idempotent create: %v, created=%v", err, created)
	}

	put(t, again.Parts[1].URL, data[domain.MinPartSize:])
	done, created, err := e.r.CompleteUpload(e.ctx, p, v.Upload.ID)
	if err != nil || !created {
		t.Fatalf("complete: %v, created=%v", err, created)
	}
	rec := done.Recording
	if rec == nil || rec.ID != v.Upload.RecordingID || rec.Status != domain.StatusQueued || rec.Version != 1 ||
		rec.Title != "Планёрка" || rec.Bytes != int64(len(data)) || rec.ModelPreset != "fast" {
		t.Fatalf("recording = %+v", rec)
	}
	if size, err := e.objects.ObjectSize(e.ctx, rec.S3Key); err != nil || size != int64(len(data)) {
		t.Fatalf("object size = %d, %v", size, err)
	}

	// Повтор complete и повтор POST — та же запись, без второго события.
	if again, created, err := e.r.CompleteUpload(e.ctx, p, v.Upload.ID); err != nil || created || again.Recording.ID != rec.ID {
		t.Fatalf("repeat complete: %v, created=%v", err, created)
	}
	if again, _, err := e.r.CreateUpload(e.ctx, p, key, r); err != nil || again.Status != domain.UploadCompleted || again.Recording.ID != rec.ID {
		t.Fatalf("repeat create after complete: %+v, %v", again, err)
	}
	ob := e.outbox(t)
	if len(ob) != 1 || ob[0].Topic != events.STTRequested {
		t.Fatalf("outbox = %+v", ob)
	}
	want := events.STTRequest{RecordingID: rec.ID, UserID: p.UserID, Version: 1, S3Key: rec.S3Key, ContentType: "audio/mp4", ModelPreset: "fast"}
	got := ob[0].Payload
	got.RequestedAt = time.Time{}
	if got != want {
		t.Errorf("event = %+v, want %+v", got, want)
	}

	// Тот же файл с другим ключом: дубль, без загрузки.
	dup, created, err := e.r.CreateUpload(e.ctx, p, uuid.New(), r)
	if err != nil || !created || !dup.Upload.Duplicate || dup.Status != domain.UploadCompleted ||
		dup.Recording == nil || dup.Recording.ID != rec.ID || dup.Parts != nil {
		t.Fatalf("duplicate = %+v, %v", dup, err)
	}

	// Ссылка на исходник отдаёт ровно загруженные байты.
	url, err := e.r.OriginalURL(e.ctx, p, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !bytes.Equal(body, data) {
		t.Fatalf("download: HTTP %d, %d bytes", res.StatusCode, len(body))
	}
	if cd := res.Header.Get("Content-Disposition"); cd == "" {
		t.Error("download has no Content-Disposition")
	}
}

func TestUploadValidation(t *testing.T) {
	e := newRecEnv(t)
	p := e.principal(t, "Аня")
	long := float32(3000)
	for name, tc := range map[string]struct {
		req  domain.UploadRequest
		want error
	}{
		"not audio":  {domain.UploadRequest{Filename: "a.pdf", ContentType: "application/pdf", Bytes: 10}, domain.ErrUnsupportedMedia},
		"too large":  {domain.UploadRequest{Filename: "a.m4a", ContentType: "audio/mp4", Bytes: 51 << 20}, domain.ErrFileTooLarge},
		"too long":   {domain.UploadRequest{Filename: "a.m4a", ContentType: "audio/mp4", Bytes: 10, DurationSeconds: &long}, domain.ErrAudioTooLong},
		"bad preset": {domain.UploadRequest{Filename: "a.m4a", ContentType: "audio/mp4", Bytes: 10, ModelPreset: ptr("huge")}, domain.ErrValidation},
		"bad sha":    {domain.UploadRequest{Filename: "a.m4a", ContentType: "audio/mp4", Bytes: 10, SHA256: ptr("XYZ")}, domain.ErrValidation},
		"empty name": {domain.UploadRequest{Filename: " / ", ContentType: "audio/mp4", Bytes: 10}, domain.ErrValidation},
	} {
		if _, _, err := e.r.CreateUpload(e.ctx, p, uuid.New(), tc.req); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestUploadAbortAndExpiry(t *testing.T) {
	e := newRecEnv(t)
	p := e.principal(t, "Аня")
	data := audio(1000, 1)

	v, _, err := e.r.CreateUpload(e.ctx, p, uuid.New(), req("a.m4a", data))
	if err != nil {
		t.Fatal(err)
	}
	put(t, v.Parts[0].URL, data)
	if err := e.r.AbortUpload(e.ctx, p, v.Upload.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.objects.ListParts(e.ctx, v.Upload.S3Key, v.Upload.S3UploadID); !errors.Is(err, usecase.ErrNoSuchUpload) {
		t.Errorf("parts after abort: %v", err)
	}
	if _, _, err := e.r.CompleteUpload(e.ctx, p, v.Upload.ID); !errors.Is(err, domain.ErrUploadClosed) {
		t.Errorf("complete after abort: %v", err)
	}
	if err := e.r.AbortUpload(e.ctx, p, v.Upload.ID); !errors.Is(err, domain.ErrUploadClosed) {
		t.Errorf("second abort: %v", err)
	}

	// Брошенная загрузка: через сутки она истекла, уборка удаляет части из S3.
	v2, _, err := e.r.CreateUpload(e.ctx, p, uuid.New(), req("b.m4a", data))
	if err != nil {
		t.Fatal(err)
	}
	put(t, v2.Parts[0].URL, data)
	e.clock.Add(25 * time.Hour)
	if got, _ := e.r.GetUpload(e.ctx, p, v2.Upload.ID); got.Status != domain.UploadAborted || got.Parts != nil {
		t.Errorf("expired upload = %+v", got)
	}
	if _, _, err := e.r.CompleteUpload(e.ctx, p, v2.Upload.ID); !errors.Is(err, domain.ErrUploadClosed) {
		t.Errorf("complete expired: %v", err)
	}
	if n, err := e.r.CleanupUploads(e.ctx); err != nil || n != 1 {
		t.Fatalf("cleanup = %d, %v", n, err)
	}
	if _, err := e.objects.ListParts(e.ctx, v2.Upload.S3Key, v2.Upload.S3UploadID); !errors.Is(err, usecase.ErrNoSuchUpload) {
		t.Errorf("parts after cleanup: %v", err)
	}
	// Через неделю закрытые загрузки (с именами файлов) удаляются из базы.
	e.clock.Add(8 * 24 * time.Hour)
	if _, err := e.r.CleanupUploads(e.ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := e.pool.QueryRow(e.ctx, "SELECT count(*) FROM uploads").Scan(&left); err != nil || left != 0 {
		t.Errorf("uploads left = %d, %v", left, err)
	}
}

func TestRecordingIsolation(t *testing.T) {
	e := newRecEnv(t)
	anna, boris := e.principal(t, "Аня"), e.principal(t, "Борис")
	rec := e.upload(t, anna, "a.m4a", audio(100, 1))

	if _, err := e.r.Get(e.ctx, boris, rec.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign get: %v", err)
	}
	if _, err := e.r.Trash(e.ctx, boris, rec.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign trash: %v", err)
	}
	if _, err := e.r.OriginalURL(e.ctx, boris, rec.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign original: %v", err)
	}
	v, _, err := e.r.CreateUpload(e.ctx, anna, uuid.New(), req("b.m4a", audio(10, 2)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.r.GetUpload(e.ctx, boris, v.Upload.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign upload: %v", err)
	}
	if _, _, err := e.r.CompleteUpload(e.ctx, boris, v.Upload.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign complete: %v", err)
	}
	if page, err := e.r.List(e.ctx, boris, usecase.ListInput{}); err != nil || len(page.Items) != 0 {
		t.Errorf("foreign list = %d, %v", len(page.Items), err)
	}
}

func TestRecordingLifecycle(t *testing.T) {
	e := newRecEnv(t)
	p := e.principal(t, "Аня")
	data := audio(2000, 3)
	rec := e.upload(t, p, "Идея.m4a", data)

	if _, err := e.r.Retry(e.ctx, p, rec.ID); !errors.Is(err, domain.ErrInvalidState) {
		t.Errorf("retry queued: %v", err)
	}
	c, err := e.r.Cancel(e.ctx, p, rec.ID)
	if err != nil || c.Status != domain.StatusCanceled || c.Version != 2 {
		t.Fatalf("cancel = %+v, %v", c, err)
	}
	if _, err := e.r.Cancel(e.ctx, p, rec.ID); !errors.Is(err, domain.ErrInvalidState) {
		t.Errorf("second cancel: %v", err)
	}
	r, err := e.r.Retry(e.ctx, p, rec.ID)
	if err != nil || r.Status != domain.StatusQueued || r.Version != 3 {
		t.Fatalf("retry = %+v, %v", r, err)
	}
	if ob := e.outbox(t); len(ob) != 2 || ob[1].Payload.Version != 3 {
		t.Fatalf("outbox after retry = %+v", ob)
	}

	patched, err := e.r.Patch(e.ctx, p, rec.ID, domain.RecordingPatch{Title: ptr("  Идея про сад "), Category: ptr("Личное"), Favorite: ptr(true)})
	if err != nil || patched.Title != "Идея про сад" || !patched.TitleManual || !patched.CategoryManual || !patched.Favorite {
		t.Fatalf("patch = %+v, %v", patched, err)
	}
	if _, err := e.r.Patch(e.ctx, p, rec.ID, domain.RecordingPatch{Category: ptr("Покупки")}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("unknown category: %v", err)
	}

	if err := e.r.Delete(e.ctx, p, rec.ID); !errors.Is(err, domain.ErrNotInTrash) {
		t.Errorf("delete outside trash: %v", err)
	}
	tr, err := e.r.Trash(e.ctx, p, rec.ID)
	if err != nil || tr.DeletedAt == nil || tr.Status != domain.StatusCanceled || tr.Version != 4 {
		t.Fatalf("trash = %+v, %v (active processing is canceled)", tr, err)
	}
	if _, err := e.r.Retry(e.ctx, p, rec.ID); !errors.Is(err, domain.ErrInvalidState) {
		t.Errorf("retry in trash: %v", err)
	}
	if rs, err := e.r.Restore(e.ctx, p, rec.ID); err != nil || rs.DeletedAt != nil {
		t.Fatalf("restore = %+v, %v", rs, err)
	}
	if _, err := e.r.Trash(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}

	// Окончательное удаление: файлы в S3, запись и загрузки с именем файла (GDPR).
	if err := e.r.Delete(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.objects.ObjectSize(e.ctx, rec.S3Key); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("object after delete: %v", err)
	}
	if _, err := e.r.Get(e.ctx, p, rec.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("get after delete: %v", err)
	}
	var uploads int
	if err := e.pool.QueryRow(e.ctx, "SELECT count(*) FROM uploads WHERE recording_id = $1", rec.ID).Scan(&uploads); err != nil || uploads != 0 {
		t.Errorf("uploads after delete = %d, %v", uploads, err)
	}
	if err := e.r.Delete(e.ctx, p, rec.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	// Тот же файл после удаления загружается заново как новая запись.
	if again := e.upload(t, p, "Идея.m4a", data); again.ID == rec.ID {
		t.Error("re-upload reused deleted id")
	}
}

func TestListRecordings(t *testing.T) {
	e := newRecEnv(t)
	p := e.principal(t, "Аня")
	titles := []string{"Встреча с командой", "Список покупок", "Идея приложения", "Встречи на неделе", "Звонок врачу"}
	recs := make([]domain.Recording, len(titles))
	for i, title := range titles {
		recs[i] = e.upload(t, p, title+".m4a", audio(100+i, byte(i)))
		e.clock.Add(time.Second)
	}

	// Новые сверху, страницы по курсору без пропусков и повторов.
	var seen []uuid.UUID
	var cursor *string
	for range 3 {
		page, err := e.r.List(e.ctx, p, usecase.ListInput{Cursor: cursor, Limit: ptr(2)})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Items {
			seen = append(seen, r.ID)
		}
		if cursor = page.NextCursor; cursor == nil {
			break
		}
	}
	if len(seen) != 5 || seen[0] != recs[4].ID || seen[4] != recs[0].ID {
		t.Fatalf("pages = %v", seen)
	}

	// Поиск с русской морфологией: «встреча» находит и «Встречи на неделе».
	page, err := e.r.List(e.ctx, p, usecase.ListInput{Query: ptr("встреча")})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("search = %d, %v", len(page.Items), err)
	}

	if _, err := e.r.Trash(e.ctx, p, recs[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.r.Patch(e.ctx, p, recs[2].ID, domain.RecordingPatch{Favorite: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if page, _ := e.r.List(e.ctx, p, usecase.ListInput{}); len(page.Items) != 4 {
		t.Errorf("archive = %d, want 4 (trash hidden)", len(page.Items))
	}
	if page, _ := e.r.List(e.ctx, p, usecase.ListInput{Trash: true}); len(page.Items) != 1 || page.Items[0].ID != recs[1].ID {
		t.Errorf("trash = %+v", page.Items)
	}
	if page, _ := e.r.List(e.ctx, p, usecase.ListInput{Favorite: ptr(true)}); len(page.Items) != 1 || page.Items[0].ID != recs[2].ID {
		t.Errorf("favorites = %+v", page.Items)
	}
	if page, _ := e.r.List(e.ctx, p, usecase.ListInput{Status: ptr("queued")}); len(page.Items) != 4 {
		t.Errorf("queued = %d, want 4 (trashed one is hidden)", len(page.Items))
	}

	// Опрос изменений: updated_since возвращает изменённые записи, включая ушедшие в корзину.
	// Сдвигаем все записи на час назад в обход триггера updated_at; since — по часам базы.
	if _, err := e.pool.Exec(e.ctx, `ALTER TABLE recordings DISABLE TRIGGER recordings_set_updated_at;
		UPDATE recordings SET updated_at = now() - interval '1 hour';
		ALTER TABLE recordings ENABLE TRIGGER recordings_set_updated_at`); err != nil {
		t.Fatal(err)
	}
	var since time.Time
	if err := e.pool.QueryRow(e.ctx, "SELECT now() - interval '30 minutes'").Scan(&since); err != nil {
		t.Fatal(err)
	}
	if _, err := e.r.Restore(e.ctx, p, recs[1].ID); err != nil {
		t.Fatal(err)
	}
	page, err = e.r.List(e.ctx, p, usecase.ListInput{UpdatedSince: &since})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != recs[1].ID {
		t.Fatalf("updated_since = %+v, %v", page.Items, err)
	}

	for name, in := range map[string]usecase.ListInput{
		"bad cursor": {Cursor: ptr("not-a-cursor")},
		"bad limit":  {Limit: ptr(500)},
		"bad status": {Status: ptr("done")},
	} {
		if _, err := e.r.List(e.ctx, p, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAdminSeesRecordingStats(t *testing.T) {
	e := newRecEnv(t)
	p := e.principal(t, "Аня")
	e.upload(t, p, "a.m4a", audio(300, 1))
	e.upload(t, p, "b.m4a", audio(700, 2))
	stats, err := e.a.ListUsers(e.ctx, usecase.SystemAdmin)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range stats {
		if s.ID == p.UserID {
			found = true
			if s.RecordingsCount != 2 || s.StorageBytes != 1000 {
				t.Errorf("stats = %d recordings, %d bytes", s.RecordingsCount, s.StorageBytes)
			}
		}
	}
	if !found {
		t.Error("user not listed")
	}
}

// publisher — брокер в памяти для проверки relay.
type publisher struct {
	failAfter int
	got       []string
}

func (p *publisher) Publish(_ context.Context, topic, id string, _ []byte) error {
	if p.failAfter >= 0 && len(p.got) >= p.failAfter {
		return errors.New("broker unavailable")
	}
	p.got = append(p.got, topic+"#"+id)
	return nil
}

func TestOutboxRelayKeepsOrderAndRetries(t *testing.T) {
	e := newRecEnv(t)
	p := e.principal(t, "Аня")
	for i := range 3 {
		e.upload(t, p, fmt.Sprintf("%d.m4a", i), audio(10+i, byte(i)))
	}
	pub := &publisher{failAfter: 1}
	relay := usecase.NewOutboxRelay(e.store.Outbox(), pub, nil)

	n, err := relay.PublishBatch(e.ctx, 10)
	if n != 1 || err == nil {
		t.Fatalf("first batch = %d, %v (broker fails after one)", n, err)
	}
	var lastErr string
	if err := e.pool.QueryRow(e.ctx, "SELECT last_error FROM outbox WHERE published_at IS NULL ORDER BY id LIMIT 1").Scan(&lastErr); err != nil || lastErr == "" {
		t.Errorf("failure not recorded: %q, %v", lastErr, err)
	}

	pub.failAfter = -1
	if n, err := relay.PublishBatch(e.ctx, 10); n != 2 || err != nil {
		t.Fatalf("second batch = %d, %v", n, err)
	}
	if n, _ := relay.PublishBatch(e.ctx, 10); n != 0 {
		t.Errorf("nothing left, published %d", n)
	}
	// Порядок публикации — порядок событий в outbox, повторов нет.
	var ids []string
	rows, err := e.pool.Query(e.ctx, "SELECT topic || '#' || id FROM outbox ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		ids = append(ids, s)
	}
	rows.Close()
	if fmt.Sprint(pub.got) != fmt.Sprint(ids) {
		t.Errorf("published %v, outbox %v", pub.got, ids)
	}
}

func ptr[T any](v T) *T { return &v }
