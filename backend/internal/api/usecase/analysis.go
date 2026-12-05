package usecase

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// enqueueAnalysis ставит запрос разбора в outbox текущей транзакции: в очередь пресета записи.
// Нужна принятая расшифровка; тексты через брокер не идут, только ключ в S3.
func enqueueAnalysis(ctx context.Context, s RecordingStore, rec domain.Recording, now time.Time) error {
	t, err := s.GetTranscript(ctx, rec.ID)
	if err != nil {
		return err
	}
	tz, err := s.UserTimezone(ctx, rec.UserID)
	if err != nil {
		return err
	}
	recordedAt := rec.CreatedAt
	if rec.RecordedAt != nil {
		recordedAt = *rec.RecordedAt
	}
	return s.EnqueueEvent(ctx, events.AnalysisQueue(rec.ModelPreset), events.AnalysisRequest{
		RecordingID:   rec.ID,
		UserID:        rec.UserID,
		Version:       rec.Version,
		ModelPreset:   rec.ModelPreset,
		TranscriptKey: t.S3Key,
		RecordedAt:    recordedAt.UTC(),
		Timezone:      tz,
		Categories:    domain.Categories,
		RequestedAt:   now,
	})
}

// loadDetail дополняет запись расшифровкой, разбором и задачами: каждый ответ с RecordingDetail несёт их
// целиком, чтобы клиент мог заменить карточку ответом на любое действие.
func loadDetail(ctx context.Context, s RecordingStore, rec domain.Recording) (domain.RecordingDetail, error) {
	d := domain.RecordingDetail{Recording: rec}
	t, err := s.GetTranscript(ctx, rec.ID)
	switch {
	case err == nil:
		d.Transcript = &t
	case !errors.Is(err, domain.ErrNotFound):
		return domain.RecordingDetail{}, err
	}
	a, err := s.GetAnalysis(ctx, rec.ID)
	switch {
	case err == nil:
		d.Analysis = &a
	case !errors.Is(err, domain.ErrNotFound):
		return domain.RecordingDetail{}, err
	}
	if d.Tasks, err = s.RecordingTasks(ctx, rec.ID, false); err != nil {
		return domain.RecordingDetail{}, err
	}
	for i := range d.Tasks {
		d.Tasks[i].RecordingTitle = rec.Title
	}
	return d, nil
}

// Analyses — разборы записей: переразбор, задачи, идеи, пресеты моделей, экспорт.
type Analyses struct {
	store   RecordingStore
	queues  QueueInspector
	presets []string // первый — по умолчанию
	now     func() time.Time
}

// NewAnalyses создаёт сценарии. now == nil — системные часы.
func NewAnalyses(store RecordingStore, queues QueueInspector, presets []string, now func() time.Time) *Analyses {
	if now == nil {
		now = time.Now
	}
	return &Analyses{store: store, queues: queues, presets: presets, now: now}
}

func (a *Analyses) clock() time.Time { return a.now().UTC().Truncate(time.Microsecond) }

// Models — пресеты и их доступность: доступен пресет, у очереди которого есть обработчик. Брокер недоступен —
// все пресеты недоступны (записи подождут в outbox), а не ошибка списка.
func (a *Analyses) Models(ctx context.Context) ([]domain.ModelPreset, string) {
	out := make([]domain.ModelPreset, len(a.presets))
	for i, id := range a.presets {
		n, err := a.queues.Consumers(ctx, events.AnalysisQueue(id))
		out[i] = domain.PresetInfo(id, err == nil && n > 0)
	}
	return out, a.presets[0]
}

// Reanalyze разбирает готовую расшифровку заново другим пресетом. Пресет без обработчика — ErrModelUnavailable:
// пользователь выбрал модель, чтобы получить ответ сейчас, а не ждать неизвестно сколько.
func (a *Analyses) Reanalyze(ctx context.Context, p domain.Principal, id uuid.UUID, preset string) (domain.RecordingDetail, error) {
	if !slices.Contains(a.presets, preset) {
		return domain.RecordingDetail{}, &domain.ValidationError{Field: "model_preset", Message: "unknown model preset"}
	}
	if n, err := a.queues.Consumers(ctx, events.AnalysisQueue(preset)); err != nil || n == 0 {
		return domain.RecordingDetail{}, domain.ErrModelUnavailable
	}
	var out domain.Recording
	err := a.store.InTx(ctx, func(s RecordingStore) error {
		rec, err := s.GetRecordingForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if _, err := s.GetTranscript(ctx, rec.ID); errors.Is(err, domain.ErrNotFound) {
			return domain.ErrInvalidState
		} else if err != nil {
			return err
		}
		if err := rec.Reanalyze(preset); err != nil {
			return err
		}
		if out, err = s.SaveRecording(ctx, rec); err != nil {
			return err
		}
		return enqueueAnalysis(ctx, s, out, a.clock())
	})
	if err != nil {
		return domain.RecordingDetail{}, err
	}
	return loadDetail(ctx, a.store, out)
}

// TaskListInput — фильтры задач из запроса.
type TaskListInput struct {
	Status      *string
	RecordingID *uuid.UUID
	DueFrom     *time.Time
	DueTo       *time.Time
	Cursor      *string
	Limit       *int
}

// TaskPage — страница задач.
type TaskPage struct {
	Items      []domain.Task
	NextCursor *string
}

// ListTasks — задачи пользователя из всех записей вне корзины.
func (a *Analyses) ListTasks(ctx context.Context, p domain.Principal, in TaskListInput) (TaskPage, error) {
	limit, after, err := pageParams(in.Limit, in.Cursor)
	if err != nil {
		return TaskPage{}, err
	}
	f := TaskFilter{UserID: p.UserID, RecordingID: in.RecordingID, DueFrom: in.DueFrom, DueTo: in.DueTo, After: after, Limit: limit}
	if in.Status != nil {
		st, err := domain.ParseTaskStatus(*in.Status)
		if err != nil {
			return TaskPage{}, err
		}
		f.Status = &st
	}
	items, err := a.store.ListTasks(ctx, f)
	if err != nil {
		return TaskPage{}, err
	}
	page := TaskPage{Items: items}
	if len(items) == limit {
		last := items[len(items)-1]
		c := encodeCursor(RecordingCursor{CreatedAt: last.CreatedAt, ID: last.ID})
		page.NextCursor = &c
	}
	return page, nil
}

// PatchTask — принять, отклонить, выполнить, отредактировать задачу.
func (a *Analyses) PatchTask(ctx context.Context, p domain.Principal, id uuid.UUID, patch domain.TaskPatch) (domain.Task, error) {
	var out domain.Task
	err := a.store.InTx(ctx, func(s RecordingStore) error {
		t, err := s.GetTaskForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if err := t.Apply(patch); err != nil {
			return err
		}
		out, err = s.SaveTask(ctx, t)
		return err
	})
	return out, err
}

// IdeaPage — страница идей.
type IdeaPage struct {
	Items      []domain.Idea
	NextCursor *string
}

// ListIdeas — идеи из всех записей вне корзины, новые сверху.
func (a *Analyses) ListIdeas(ctx context.Context, p domain.Principal, cursor *string, limitIn *int) (IdeaPage, error) {
	limit, after, err := pageParams(limitIn, cursor)
	if err != nil {
		return IdeaPage{}, err
	}
	items, err := a.store.ListIdeas(ctx, IdeaFilter{UserID: p.UserID, After: after, Limit: limit})
	if err != nil {
		return IdeaPage{}, err
	}
	page := IdeaPage{Items: items}
	if len(items) == limit {
		last := items[len(items)-1]
		c := encodeCursor(RecordingCursor{CreatedAt: last.CreatedAt, ID: last.ID})
		page.NextCursor = &c
	}
	return page, nil
}

// Export — запись текстом (Markdown или простой текст) для «Поделиться».
func (a *Analyses) Export(ctx context.Context, p domain.Principal, id uuid.UUID, section domain.ExportSection, format domain.ExportFormat) (string, error) {
	rec, err := a.store.GetRecording(ctx, p.UserID, id)
	if err != nil {
		return "", err
	}
	d, err := loadDetail(ctx, a.store, rec)
	if err != nil {
		return "", err
	}
	tz, err := a.store.UserTimezone(ctx, p.UserID)
	if err != nil {
		return "", err
	}
	return domain.Export(d, section, format, tz)
}

// pageParams разбирает размер страницы (1..100, по умолчанию 50) и курсор.
func pageParams(limit *int, cursor *string) (int, *RecordingCursor, error) {
	n := 50
	if limit != nil {
		if *limit < 1 || *limit > 100 {
			return 0, nil, &domain.ValidationError{Field: "limit", Message: "must be 1 to 100"}
		}
		n = *limit
	}
	if cursor == nil {
		return n, nil, nil
	}
	c, err := decodeCursor(*cursor)
	if err != nil {
		return 0, nil, err
	}
	return n, &c, nil
}

// proposedTasks — задачи из разбора с новыми id. created_at убывает по порядку в разборе: лента «новые сверху»
// показывает задачи одного разбора в том же порядке.
func proposedTasks(rec domain.Recording, items []events.AnalysisTask, now time.Time) ([]domain.Task, error) {
	out := make([]domain.Task, 0, len(items))
	for i, it := range items {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}
		t := domain.Task{
			ID: id, RecordingID: rec.ID, UserID: rec.UserID, Status: domain.TaskSuggested,
			Text: clip(it.Text, 4000), Evidence: clip(it.Evidence, 4000), DueHint: clip(it.DueHint, 4000),
			CreatedAt: now.Add(-time.Duration(i) * time.Microsecond),
		}
		if it.DueAt != nil {
			at := it.DueAt.UTC()
			t.DueAt, t.DueHasTime = &at, it.DueHasTime
		}
		if it.SegmentStart != nil && *it.SegmentStart >= 0 {
			s := float32(*it.SegmentStart)
			t.SegmentStart = &s
		}
		if t.Text != "" {
			out = append(out, t)
		}
	}
	return out, nil
}

// clip обрезает строку до n символов, без пробелов по краям.
func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
