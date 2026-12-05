package domain_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

func queued() domain.Recording {
	return domain.Recording{Status: domain.StatusQueued, Version: 2}
}

func TestTranscriptionProgress(t *testing.T) {
	r := queued()
	if err := r.TranscriptionProgress(2, 0); err != nil || r.Status != domain.StatusTranscribing || *r.Progress != 0 {
		t.Fatalf("start: %v %+v", err, r)
	}
	_ = r.TranscriptionProgress(2, 0.6)
	_ = r.TranscriptionProgress(2, 0.4) // пришло позже, отправлено раньше
	if *r.Progress != 0.6 {
		t.Errorf("progress went back: %v", *r.Progress)
	}
	_ = r.TranscriptionProgress(2, math.NaN())
	_ = r.TranscriptionProgress(2, 7)
	if *r.Progress != 1 {
		t.Errorf("progress = %v", *r.Progress)
	}
	if err := r.TranscriptionProgress(1, 0.9); !errors.Is(err, domain.ErrStale) {
		t.Errorf("old version: %v", err)
	}
	c := queued()
	_ = c.Cancel()
	if err := c.TranscriptionProgress(c.Version, 0.5); !errors.Is(err, domain.ErrStale) {
		t.Errorf("canceled: %v", err)
	}
}

func transcription(text string) domain.Transcription {
	return domain.Transcription{
		Language: "ru", Model: "m", DurationSeconds: 12.5, Peaks: []float32{0.2, 1},
		Segments: []domain.Segment{{Start: 0, End: 2, Text: text}}, PlaybackKey: "k/playback.m4a", PlaybackBytes: 100,
	}
}

func TestCompleteTranscription(t *testing.T) {
	r := queued()
	_ = r.TranscriptionProgress(2, 0.5)
	if err := r.CompleteTranscription(2, transcription(" Купить хлеб ")); err != nil {
		t.Fatal(err)
	}
	if r.Status != domain.StatusAnalyzing || r.Progress != nil || *r.DurationSeconds != 12.5 || *r.PlaybackKey != "k/playback.m4a" || len(r.Peaks) != 2 {
		t.Errorf("transcribed = %+v", r)
	}
	if err := r.CompleteTranscription(2, transcription("ещё раз")); !errors.Is(err, domain.ErrStale) {
		t.Errorf("second completion: %v", err)
	}
	if err := r.TranscriptionProgress(2, 0.9); !errors.Is(err, domain.ErrStale) || r.Status != domain.StatusAnalyzing {
		t.Errorf("late progress must not reopen: %v %s", err, r.Status)
	}

	silent := queued()
	if err := silent.CompleteTranscription(2, transcription("  ")); err != nil {
		t.Fatal(err)
	}
	if silent.Status != domain.StatusError || *silent.ErrorCode != domain.ErrorNoSpeech || silent.PlaybackKey == nil {
		t.Errorf("no speech = %+v (playback must stay)", silent)
	}
	if err := silent.Retry(false); err != nil || silent.Status != domain.StatusQueued || silent.ErrorCode != nil {
		t.Errorf("retry after no speech: %v %+v", err, silent)
	}
}

func TestFailAndStall(t *testing.T) {
	r := queued()
	if err := r.FailTranscription(2, domain.ErrorAudioTooLong); err != nil || r.Status != domain.StatusError ||
		*r.ErrorCode != domain.ErrorAudioTooLong || *r.ErrorMessage == "" {
		t.Errorf("fail: %v %+v", err, r)
	}
	u := queued()
	_ = u.FailTranscription(2, "segfault")
	if *u.ErrorCode != domain.ErrorInternal {
		t.Errorf("unknown code = %s", *u.ErrorCode)
	}

	s := queued()
	if err := s.Stall(); !errors.Is(err, domain.ErrInvalidState) {
		t.Errorf("stall queued: %v", err) // в очереди можно ждать сколько угодно
	}
	_ = s.TranscriptionProgress(2, 0.1)
	if err := s.Stall(); err != nil || s.Status != domain.StatusError || s.Version != 3 || *s.ErrorCode != domain.ErrorInternal {
		t.Errorf("stall: %v %+v", err, s)
	}

	a := analyzing()
	if err := a.Stall(); err != nil || a.Status != domain.StatusError || a.Version != 3 || *a.ErrorCode != domain.ErrorAnalysisFailed {
		t.Errorf("stalled analysis: %v %+v", err, a)
	}
}

// analyzing — запись версии 2 с готовой расшифровкой, идёт разбор.
func analyzing() *domain.Recording {
	r := queued()
	_ = r.CompleteTranscription(2, transcription("Купить хлеб"))
	return &r
}

func TestCompleteAnalysis(t *testing.T) {
	r := analyzing()
	if err := r.CompleteAnalysis(1, domain.Analysis{Title: "Старое"}); !errors.Is(err, domain.ErrStale) {
		t.Errorf("old version: %v", err)
	}
	if err := r.CompleteAnalysis(2, domain.Analysis{Title: " Покупки ", Category: "Личное", ModelPreset: "smart"}); err != nil {
		t.Fatal(err)
	}
	if r.Status != domain.StatusReady || r.Title != "Покупки" || r.Category != "Личное" || r.ModelPreset != "smart" || r.ErrorCode != nil {
		t.Errorf("ready = %+v", r)
	}
	if err := r.CompleteAnalysis(2, domain.Analysis{Title: "Дубль"}); !errors.Is(err, domain.ErrStale) {
		t.Errorf("second completion: %v", err)
	}

	// Ручные название и категория разбор не трогает; категория вне списка не принимается.
	m := analyzing()
	m.Title, m.TitleManual, m.Category = "Моё", true, "Мысли"
	_ = m.CompleteAnalysis(2, domain.Analysis{Title: "Чужое", Category: "Покупки"})
	if m.Title != "Моё" || m.Category != "Мысли" {
		t.Errorf("manual = %q %q", m.Title, m.Category)
	}
	long := analyzing()
	_ = long.CompleteAnalysis(2, domain.Analysis{Title: strings.Repeat("я", 300)})
	if utf8.RuneCountInString(long.Title) != 180 {
		t.Errorf("title not capped: %d", utf8.RuneCountInString(long.Title))
	}

	f := analyzing()
	if err := f.FailAnalysis(2, "llm_down"); err != nil || f.Status != domain.StatusError || *f.ErrorCode != domain.ErrorAnalysisFailed {
		t.Errorf("fail analysis: %v %+v", err, f)
	}
	if err := f.Retry(true); err != nil || f.Status != domain.StatusAnalyzing || f.Version != 3 {
		t.Errorf("retry analysis: %v %+v", err, f)
	}
}

func TestPendingPreset(t *testing.T) {
	r := analyzing()
	if p := (domain.RecordingDetail{Recording: *r}).PendingPreset(); p != nil {
		t.Errorf("first analysis is not a reanalysis: %v", *p)
	}
	_ = r.CompleteAnalysis(2, domain.Analysis{ModelPreset: "fast"})
	_ = r.Reanalyze("smart")
	if p := (domain.RecordingDetail{Recording: *r, Analysis: &domain.Analysis{}}).PendingPreset(); p == nil || *p != "smart" {
		t.Errorf("pending = %v", p)
	}
}

func TestTranscriptText(t *testing.T) {
	got := domain.TranscriptText([]domain.Segment{{Text: " Привет."}, {Text: ""}, {Text: "Как дела? "}})
	if got != "Привет. Как дела?" {
		t.Errorf("text = %q", got)
	}
}

func TestTaskApply(t *testing.T) {
	due := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	base := func() domain.Task {
		return domain.Task{Text: "Позвонить маме", Status: domain.TaskSuggested, DueAt: &due}
	}
	if task := base(); !errors.Is(task.Apply(domain.TaskPatch{}), domain.ErrValidation) {
		t.Error("empty patch must fail")
	}
	accepted := domain.TaskAccepted
	task := base()
	if err := task.Apply(domain.TaskPatch{Status: &accepted}); err != nil || task.Status != accepted || task.Edited {
		t.Errorf("accept: %v %+v", err, task)
	}
	same := " Позвонить маме "
	if err := task.Apply(domain.TaskPatch{Text: &same}); err != nil || task.Edited {
		t.Errorf("same text must not mark edited: %+v", task)
	}
	task = base()
	if err := task.Apply(domain.TaskPatch{ClearDue: true}); err != nil || task.DueAt != nil || !task.Edited {
		t.Errorf("clear due: %+v", task)
	}
	task = base()
	moved := due.Add(24 * time.Hour)
	if err := task.Apply(domain.TaskPatch{DueAt: &moved}); err != nil || !task.DueAt.Equal(moved) || !task.DueHasTime {
		t.Errorf("move due: %+v", task)
	}
	no := false
	if task := (domain.Task{Text: "x"}); !errors.Is(task.Apply(domain.TaskPatch{DueHasTime: &no}), domain.ErrValidation) {
		t.Error("due_has_time without due_at must fail")
	}
	empty := "  "
	if task := base(); !errors.Is(task.Apply(domain.TaskPatch{Text: &empty}), domain.ErrValidation) {
		t.Error("empty text must fail")
	}
}

func TestMergeTasks(t *testing.T) {
	id := func(n byte) uuid.UUID { return uuid.UUID{n} }
	existing := []domain.Task{
		{ID: id(1), Text: "Купить хлеб", Status: domain.TaskSuggested},
		{ID: id(2), Text: "Позвонить маме", Status: domain.TaskDismissed},
		{ID: id(3), Text: "Отчёт", Status: domain.TaskSuggested, Edited: true},
		{ID: id(4), Text: "Сходить в банк", Status: domain.TaskAccepted},
	}
	proposed := []domain.Task{
		{Text: "купить хлеб."}, {Text: "Позвонить  маме"}, {Text: "Сходить в банк"}, {Text: "Записаться к врачу"}, {Text: "Записаться к врачу"},
	}
	drop, add := domain.MergeTasks(existing, proposed)
	if len(drop) != 1 || drop[0] != id(1) {
		t.Errorf("drop = %v", drop)
	}
	var texts []string
	for _, a := range add {
		texts = append(texts, a.Text)
	}
	if strings.Join(texts, "|") != "купить хлеб.|Записаться к врачу" {
		t.Errorf("add = %v", texts)
	}
}
