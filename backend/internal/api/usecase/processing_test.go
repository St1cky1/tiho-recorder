// События конвейера на настоящих Postgres и S3: принятие результата, отбрасывание устаревшего, уборка файлов.
package usecase_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	pipes3 "github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/s3"
)

const fakePlayback = "вымышленный m4a"

type procEnv struct {
	*recEnv
	p      *usecase.Processing
	writer *pipes3.Store // кладёт файлы, как это делает pipeline
}

func newProcEnv(t *testing.T) *procEnv {
	t.Helper()
	e := newRecEnv(t)
	return &procEnv{recEnv: e, p: usecase.NewProcessing(e.store, e.objects, nil), writer: pipes3.New(e.s3cfg)}
}

// produce кладёт в S3 то, что сделал бы pipeline для версии записи, и возвращает событие stt.completed.
func (e *procEnv) produce(t *testing.T, rec domain.Recording, version int, segments ...events.Segment) events.STTResult {
	t.Helper()
	prefix := events.DerivedPrefix(rec.UserID, rec.ID, version)
	if segments == nil {
		segments = []events.Segment{}
	}
	art, _ := json.Marshal(events.TranscriptArtifact{
		Language: "ru", Model: "fake-stt", DurationSeconds: 61.5, Segments: segments, Peaks: []float32{0.1, 0.9, 1},
	})
	if err := e.writer.Put(e.ctx, prefix+"transcript.json", art, "application/json"); err != nil {
		t.Fatal(err)
	}
	playback := []byte(fakePlayback)
	if err := e.writer.Put(e.ctx, prefix+"playback.m4a", playback, "audio/mp4"); err != nil {
		t.Fatal(err)
	}
	return events.STTResult{
		RecordingID: rec.ID, UserID: rec.UserID, Version: version,
		TranscriptKey: prefix + "transcript.json", PlaybackKey: prefix + "playback.m4a", PlaybackBytes: int64(len(playback)),
		DurationSeconds: 61.5, CompletedAt: time.Now(),
	}
}

func (e *procEnv) exists(t *testing.T, key string) bool {
	t.Helper()
	_, err := e.objects.ObjectSize(e.ctx, key)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

// lastAnalysisRequest — последний запрос разбора в outbox для очереди пресета.
func (e *procEnv) lastAnalysisRequest(t *testing.T, preset string) events.AnalysisRequest {
	t.Helper()
	var body []byte
	err := e.pool.QueryRow(e.ctx, "SELECT payload FROM outbox WHERE topic = $1 ORDER BY id DESC LIMIT 1", events.AnalysisQueue(preset)).Scan(&body)
	if err != nil {
		t.Fatalf("no analysis request for %s: %v", preset, err)
	}
	var req events.AnalysisRequest
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	return req
}

func progress(rec domain.Recording, version int, p float64) events.STTProgressEvent {
	return events.STTProgressEvent{RecordingID: rec.ID, UserID: rec.UserID, Version: version, Progress: p, At: time.Now()}
}

func msgID(topic string, rec domain.Recording, version int) string {
	return events.ResultMessageID(topic, rec.ID, version)
}

func TestProcessingHappyPath(t *testing.T) {
	e := newProcEnv(t)
	p := e.principal(t, "Маша")
	rec := e.upload(t, p, "Планёрка.m4a", audio(2000, 1))

	if err := e.p.STTProgress(e.ctx, progress(rec, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := e.p.STTProgress(e.ctx, progress(rec, 1, 0.4)); err != nil {
		t.Fatal(err)
	}
	got, _ := e.r.Get(e.ctx, p, rec.ID)
	if got.Status != domain.StatusTranscribing || *got.Progress != 0.4 || got.Transcript != nil {
		t.Fatalf("transcribing = %+v", got.Recording)
	}

	ev := e.produce(t, rec, 1,
		events.Segment{Start: 0, End: 4, Text: "Нужно купить хлеба к ужину."},
		events.Segment{Start: 4, End: 9, Text: "Позвонить маме в пятницу."},
	)
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, rec, 1), ev); err != nil {
		t.Fatal(err)
	}
	got, err := e.r.Get(e.ctx, p, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.StatusAnalyzing || got.Progress != nil || *got.DurationSeconds != 61.5 || len(got.Peaks) != 3 || *got.PlaybackBytes != int64(len(fakePlayback)) {
		t.Fatalf("transcribed = %+v", got.Recording)
	}
	// Запрос разбора — в очередь пресета записи, с ключом расшифровки и поясом пользователя; без текста.
	areq := e.lastAnalysisRequest(t, "fast")
	if areq.RecordingID != rec.ID || areq.Version != 1 || areq.TranscriptKey != ev.TranscriptKey ||
		areq.Timezone != "Europe/Berlin" || len(areq.Categories) != 4 || !areq.RecordedAt.Equal(rec.CreatedAt) {
		t.Errorf("analysis request = %+v", areq)
	}
	tr := got.Transcript
	if tr == nil || tr.Text != "Нужно купить хлеба к ужину. Позвонить маме в пятницу." || len(tr.Segments) != 2 ||
		tr.Segments[1].Start != 4 || tr.Language != "ru" || tr.Model != "fake-stt" {
		t.Fatalf("transcript = %+v", tr)
	}

	// Поиск с русской морфологией находит запись по расшифровке, а не только по названию.
	for _, q := range []string{"хлеб", "позвонить маме", "планёрка"} {
		page, err := e.r.List(e.ctx, p, usecase.ListInput{Query: &q})
		if err != nil || len(page.Items) != 1 {
			t.Errorf("search %q: %d items, %v", q, len(page.Items), err)
		}
	}
	q := "молоко"
	if page, _ := e.r.List(e.ctx, p, usecase.ListInput{Query: &q}); len(page.Items) != 0 {
		t.Errorf("search %q found %d", q, len(page.Items))
	}

	// Повтор события и опоздавший прогресс ничего не меняют.
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, rec, 1), ev); err != nil {
		t.Fatal(err)
	}
	if err := e.p.STTProgress(e.ctx, progress(rec, 1, 0.9)); err != nil {
		t.Fatal(err)
	}
	again, _ := e.r.Get(e.ctx, p, rec.ID)
	if again.Status != domain.StatusAnalyzing || again.Progress != nil || !e.exists(t, ev.PlaybackKey) {
		t.Errorf("after duplicates = %+v", again.Recording)
	}

	// Плеер получает ровно сохранённые байты по диапазону.
	f, err := e.r.Playback(e.ctx, p, rec.ID)
	if err != nil || f.Size != int64(len(fakePlayback)) {
		t.Fatalf("playback = %+v, %v", f, err)
	}
	body, err := e.r.OpenPlayback(e.ctx, f, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 20)
	n, _ := body.Read(buf)
	_ = body.Close()
	if string(buf[:n]) != fakePlayback[:10] {
		t.Errorf("range = %q", buf[:n])
	}

	// Окончательное удаление стирает и расшифровку, и файлы конвейера.
	if _, err := e.r.Trash(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.r.Delete(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}
	if e.exists(t, ev.PlaybackKey) || e.exists(t, ev.TranscriptKey) {
		t.Error("derived files survived deletion")
	}
	var n2 int
	_ = e.pool.QueryRow(e.ctx, "SELECT count(*) FROM transcripts").Scan(&n2)
	if n2 != 0 {
		t.Errorf("transcripts left: %d", n2)
	}
}

func TestProcessingDiscardsStaleResults(t *testing.T) {
	e := newProcEnv(t)
	p := e.principal(t, "Маша")
	rec := e.upload(t, p, "a.m4a", audio(1000, 2))
	_ = e.p.STTProgress(e.ctx, progress(rec, 1, 0.3))

	// Пользователь отменил и повторил, пока шло распознавание версии 1.
	if _, err := e.r.Cancel(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.r.Retry(e.ctx, p, rec.ID); err != nil {
		t.Fatal(err)
	}
	old := e.produce(t, rec, 1, events.Segment{End: 1, Text: "старый результат"})
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, rec, 1), old); err != nil {
		t.Fatal(err)
	}
	got, _ := e.r.Get(e.ctx, p, rec.ID)
	if got.Status != domain.StatusQueued || got.Version != 3 || got.Transcript != nil || got.PlaybackKey != nil {
		t.Fatalf("stale result applied: %+v", got.Recording)
	}
	if e.exists(t, old.PlaybackKey) || e.exists(t, old.TranscriptKey) {
		t.Error("files of the stale run were not removed")
	}

	// Свежая версия принимается; её файлы остаются.
	fresh := e.produce(t, rec, 3, events.Segment{End: 1, Text: "новый результат"})
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, rec, 3), fresh); err != nil {
		t.Fatal(err)
	}
	got, _ = e.r.Get(e.ctx, p, rec.ID)
	if got.Status != domain.StatusAnalyzing || got.Transcript.Text != "новый результат" || !e.exists(t, fresh.PlaybackKey) {
		t.Errorf("fresh = %+v", got.Recording)
	}
	// Дубль stt.failed для принятой версии не трогает её файлы.
	if err := e.p.STTFailed(e.ctx, "dup-failed", events.STTFailure{RecordingID: rec.ID, UserID: rec.UserID, Version: 3, Code: "internal"}); err != nil {
		t.Fatal(err)
	}
	if !e.exists(t, fresh.PlaybackKey) {
		t.Error("accepted playback removed by a late failure")
	}
}

func TestProcessingFailuresAndOrphans(t *testing.T) {
	e := newProcEnv(t)
	p := e.principal(t, "Маша")

	rec := e.upload(t, p, "long.m4a", audio(1000, 3))
	stray := e.produce(t, rec, 1) // pipeline успел сделать копию для плеера до отказа
	fail := events.STTFailure{RecordingID: rec.ID, UserID: rec.UserID, Version: 1, Code: events.CodeAudioTooLong}
	if err := e.p.STTFailed(e.ctx, msgID(events.STTFailed, rec, 1), fail); err != nil {
		t.Fatal(err)
	}
	got, _ := e.r.Get(e.ctx, p, rec.ID)
	if got.Status != domain.StatusError || *got.ErrorCode != domain.ErrorAudioTooLong || got.PlaybackKey != nil {
		t.Errorf("failed = %+v", got.Recording)
	}
	if e.exists(t, stray.PlaybackKey) {
		t.Error("files of the failed run were not removed")
	}

	silent := e.upload(t, p, "silence.m4a", audio(1000, 4))
	ev := e.produce(t, silent, 1)
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, silent, 1), ev); err != nil {
		t.Fatal(err)
	}
	got, _ = e.r.Get(e.ctx, p, silent.ID)
	if got.Status != domain.StatusError || *got.ErrorCode != domain.ErrorNoSpeech || got.PlaybackKey == nil || !e.exists(t, ev.PlaybackKey) {
		t.Errorf("no speech = %+v (playback must stay)", got.Recording)
	}

	lost := e.upload(t, p, "lost.m4a", audio(1000, 5))
	ev = e.produce(t, lost, 1)
	ev.TranscriptKey = events.DerivedPrefix(lost.UserID, lost.ID, 1) + "missing.json"
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, lost, 1), ev); err != nil {
		t.Fatal(err)
	}
	got, _ = e.r.Get(e.ctx, p, lost.ID)
	if got.Status != domain.StatusError || *got.ErrorCode != domain.ErrorInternal {
		t.Errorf("missing artifact = %+v", got.Recording)
	}

	// Запись удалили навсегда, а pipeline ещё работал: его файлы удаляются, событие подтверждается.
	gone := e.upload(t, p, "gone.m4a", audio(1000, 6))
	if _, err := e.r.Trash(e.ctx, p, gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.r.Delete(e.ctx, p, gone.ID); err != nil {
		t.Fatal(err)
	}
	ev = e.produce(t, gone, 1, events.Segment{End: 1, Text: "текст"})
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, gone, 1), ev); err != nil {
		t.Fatal(err)
	}
	if e.exists(t, ev.PlaybackKey) || e.exists(t, ev.TranscriptKey) {
		t.Error("orphan files were not removed")
	}

	// Событие, нарушающее контракт (ключ вне файлов записи), отвергается без повторов.
	bad := e.produce(t, rec, 1)
	bad.TranscriptKey = "users/" + uuid.NewString() + "/recordings/x/derived/v1/transcript.json"
	if err := e.p.STTCompleted(e.ctx, "bad", bad); !errors.Is(err, usecase.ErrBadEvent) {
		t.Errorf("bad event: %v", err)
	}
}

func TestProcessingFailsStalledTranscriptions(t *testing.T) {
	e := newProcEnv(t)
	p := e.principal(t, "Маша")
	stuck := e.upload(t, p, "stuck.m4a", audio(1000, 7))
	waiting := e.upload(t, p, "waiting.m4a", audio(1000, 8))
	_ = e.p.STTProgress(e.ctx, progress(stuck, 1, 0.2))

	if n, err := e.p.FailStalled(e.ctx, time.Hour, time.Hour); err != nil || n != 0 {
		t.Fatalf("fresh progress counted as stalled: %d %v", n, err)
	}
	time.Sleep(20 * time.Millisecond)
	if n, err := e.p.FailStalled(e.ctx, 10*time.Millisecond, time.Hour); err != nil || n != 1 {
		t.Fatalf("stalled = %d, %v", n, err)
	}
	got, _ := e.r.Get(e.ctx, p, stuck.ID)
	if got.Status != domain.StatusError || got.Version != 2 || !strings.Contains(*got.ErrorMessage, "повторить") {
		t.Errorf("stalled = %+v", got.Recording)
	}
	if w, _ := e.r.Get(e.ctx, p, waiting.ID); w.Status != domain.StatusQueued {
		t.Errorf("queued recording must keep waiting: %s", w.Status)
	}
	// Опоздавший результат зависшей версии отбрасывается.
	ev := e.produce(t, stuck, 1, events.Segment{End: 1, Text: "поздно"})
	if err := e.p.STTCompleted(e.ctx, msgID(events.STTCompleted, stuck, 1), ev); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.r.Get(e.ctx, p, stuck.ID); got.Status != domain.StatusError || got.Transcript != nil {
		t.Errorf("late result applied: %+v", got.Recording)
	}
}
