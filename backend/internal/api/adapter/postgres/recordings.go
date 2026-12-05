package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres/db"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
)

// Recordings — хранилище записей, загрузок и outbox.
type Recordings struct {
	pool *pgxpool.Pool // nil внутри транзакции
	q    *db.Queries
}

var (
	_ usecase.RecordingStore = (*Recordings)(nil)
	_ usecase.OutboxStore    = outboxTx{}
)

// NewRecordings создаёт хранилище поверх пула.
func NewRecordings(pool *pgxpool.Pool) *Recordings { return &Recordings{pool: pool, q: db.New(pool)} }

func (r *Recordings) tx(ctx context.Context, fn func(*Recordings) error) error {
	if r.pool == nil {
		return fn(r)
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error { return fn(&Recordings{q: r.q.WithTx(tx)}) })
}

// InTx — транзакция для сценариев записей.
func (r *Recordings) InTx(ctx context.Context, fn func(usecase.RecordingStore) error) error {
	return r.tx(ctx, func(t *Recordings) error { return fn(t) })
}

func toRecording(r db.Recording) domain.Recording {
	return domain.Recording{
		ID:              r.ID,
		UserID:          r.UserID,
		Status:          domain.RecordingStatus(r.Status),
		Version:         int(r.Version),
		Title:           r.Title,
		TitleManual:     r.TitleManual,
		Category:        r.Category,
		CategoryManual:  r.CategoryManual,
		Favorite:        r.Favorite,
		Source:          domain.Source(r.Source),
		Filename:        r.Filename,
		ContentType:     r.ContentType,
		Bytes:           r.Bytes,
		DurationSeconds: r.DurationSeconds,
		RecordedAt:      r.RecordedAt,
		ModelPreset:     r.ModelPreset,
		S3Key:           r.S3Key,
		Progress:        r.Progress,
		PlaybackKey:     r.PlaybackKey,
		PlaybackBytes:   r.PlaybackBytes,
		Peaks:           r.Peaks,
		ErrorCode:       r.ErrorCode,
		ErrorMessage:    r.ErrorMessage,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
		DeletedAt:       r.DeletedAt,
	}
}

func toUpload(u db.Upload) domain.Upload {
	return domain.Upload{
		ID:              u.ID,
		UserID:          u.UserID,
		IdempotencyKey:  u.IdempotencyKey,
		RecordingID:     u.RecordingID,
		S3Key:           u.S3Key,
		S3UploadID:      u.S3UploadID,
		Filename:        u.Filename,
		ContentType:     u.ContentType,
		Bytes:           u.Bytes,
		PartSize:        u.PartSize,
		SHA256:          u.Sha256,
		DurationSeconds: u.DurationSeconds,
		RecordedAt:      u.RecordedAt,
		Source:          domain.Source(u.Source),
		ModelPreset:     u.ModelPreset,
		Status:          domain.UploadStatus(u.Status),
		Duplicate:       u.Duplicate,
		CreatedAt:       u.CreatedAt,
		ExpiresAt:       u.ExpiresAt,
		ClosedAt:        u.ClosedAt,
	}
}

func (r *Recordings) UserDefaultPreset(ctx context.Context, userID uuid.UUID) (string, error) {
	p, err := r.q.UserDefaultPreset(ctx, userID)
	return p, notFound(err)
}

// ─── загрузки

func (r *Recordings) CreateUpload(ctx context.Context, u domain.Upload) (domain.Upload, bool, error) {
	row, err := r.q.CreateUpload(ctx, db.CreateUploadParams{
		UserID:          u.UserID,
		IdempotencyKey:  u.IdempotencyKey,
		RecordingID:     u.RecordingID,
		S3Key:           u.S3Key,
		S3UploadID:      u.S3UploadID,
		Filename:        u.Filename,
		ContentType:     u.ContentType,
		Bytes:           u.Bytes,
		PartSize:        u.PartSize,
		Sha256:          u.SHA256,
		DurationSeconds: u.DurationSeconds,
		RecordedAt:      u.RecordedAt,
		Source:          string(u.Source),
		ModelPreset:     u.ModelPreset,
		CreatedAt:       u.CreatedAt,
		ExpiresAt:       u.ExpiresAt,
		Status:          string(u.Status),
		Duplicate:       u.Duplicate,
		ClosedAt:        u.ClosedAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Upload{}, false, nil
	}
	if err != nil {
		return domain.Upload{}, false, fmt.Errorf("create upload: %w", err)
	}
	return toUpload(row), true, nil
}

func uploadOrMissing(row db.Upload, err error) (domain.Upload, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Upload{}, false, nil
	}
	if err != nil {
		return domain.Upload{}, false, err
	}
	return toUpload(row), true, nil
}

func (r *Recordings) UploadByKey(ctx context.Context, userID, key uuid.UUID) (domain.Upload, bool, error) {
	return uploadOrMissing(r.q.GetUploadByKey(ctx, db.GetUploadByKeyParams{UserID: userID, IdempotencyKey: key}))
}

func (r *Recordings) GetUpload(ctx context.Context, userID, id uuid.UUID) (domain.Upload, bool, error) {
	return uploadOrMissing(r.q.GetUpload(ctx, db.GetUploadParams{ID: id, UserID: userID}))
}

func (r *Recordings) GetUploadForUpdate(ctx context.Context, userID, id uuid.UUID) (domain.Upload, bool, error) {
	return uploadOrMissing(r.q.GetUploadForUpdate(ctx, db.GetUploadForUpdateParams{ID: id, UserID: userID}))
}

func (r *Recordings) CloseUpload(ctx context.Context, id uuid.UUID, status domain.UploadStatus, recordingID uuid.UUID, duplicate bool, at time.Time) error {
	return r.q.CloseUpload(ctx, db.CloseUploadParams{ID: id, Status: string(status), RecordingID: recordingID, Duplicate: duplicate, ClosedAt: &at})
}

func (r *Recordings) LockExpiredUploads(ctx context.Context, now time.Time, limit int) ([]domain.Upload, error) {
	rows, err := r.q.LockExpiredUploads(ctx, db.LockExpiredUploadsParams{ExpiresAt: now, Limit: int32(min(limit, 1000))}) //nolint:gosec // ограничено выше
	if err != nil {
		return nil, err
	}
	out := make([]domain.Upload, len(rows))
	for i, u := range rows {
		out[i] = toUpload(u)
	}
	return out, nil
}

func (r *Recordings) DeleteClosedUploads(ctx context.Context, before time.Time) (int64, error) {
	return r.q.DeleteClosedUploads(ctx, &before)
}

// ─── записи

func (r *Recordings) CreateRecording(ctx context.Context, rec domain.Recording, sha256 []byte) (domain.Recording, error) {
	row, err := r.q.CreateRecording(ctx, db.CreateRecordingParams{
		ID:              rec.ID,
		UserID:          rec.UserID,
		Title:           rec.Title,
		Source:          string(rec.Source),
		Filename:        rec.Filename,
		ContentType:     rec.ContentType,
		Bytes:           rec.Bytes,
		Sha256:          sha256,
		DurationSeconds: rec.DurationSeconds,
		RecordedAt:      rec.RecordedAt,
		ModelPreset:     rec.ModelPreset,
		S3Key:           rec.S3Key,
	})
	if err != nil {
		return domain.Recording{}, fmt.Errorf("create recording: %w", err)
	}
	return toRecording(row), nil
}

func (r *Recordings) FindRecordingBySHA256(ctx context.Context, userID uuid.UUID, sum []byte) (domain.Recording, error) {
	row, err := r.q.FindRecordingBySHA256(ctx, db.FindRecordingBySHA256Params{UserID: userID, Sha256: sum})
	if err != nil {
		return domain.Recording{}, notFound(err)
	}
	return toRecording(row), nil
}

func (r *Recordings) GetRecording(ctx context.Context, userID, id uuid.UUID) (domain.Recording, error) {
	row, err := r.q.GetRecording(ctx, db.GetRecordingParams{ID: id, UserID: userID})
	if err != nil {
		return domain.Recording{}, notFound(err)
	}
	return toRecording(row), nil
}

func (r *Recordings) GetRecordingForUpdate(ctx context.Context, userID, id uuid.UUID) (domain.Recording, error) {
	row, err := r.q.GetRecordingForUpdate(ctx, db.GetRecordingForUpdateParams{ID: id, UserID: userID})
	if err != nil {
		return domain.Recording{}, notFound(err)
	}
	return toRecording(row), nil
}

func (r *Recordings) ListRecordings(ctx context.Context, f usecase.RecordingFilter) ([]domain.Recording, error) {
	p := db.ListRecordingsParams{
		UserID:       f.UserID,
		UpdatedSince: f.UpdatedSince,
		Trash:        f.Trash,
		Category:     f.Category,
		Favorite:     f.Favorite,
		Q:            f.Query,
		RowLimit:     int32(min(f.Limit, 100)), //nolint:gosec // ограничено выше
	}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	if f.After != nil {
		p.CursorCreatedAt, p.CursorID = &f.After.CreatedAt, &f.After.ID
	}
	rows, err := r.q.ListRecordings(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Recording, len(rows))
	for i, row := range rows {
		out[i] = toRecording(row)
	}
	return out, nil
}

func (r *Recordings) SaveRecording(ctx context.Context, rec domain.Recording) (domain.Recording, error) {
	row, err := r.q.SaveRecording(ctx, db.SaveRecordingParams{
		ID:              rec.ID,
		Status:          string(rec.Status),
		Version:         int32(rec.Version), //nolint:gosec // версия растёт по единице
		Title:           rec.Title,
		TitleManual:     rec.TitleManual,
		Category:        rec.Category,
		CategoryManual:  rec.CategoryManual,
		Favorite:        rec.Favorite,
		ErrorCode:       rec.ErrorCode,
		ErrorMessage:    rec.ErrorMessage,
		DeletedAt:       rec.DeletedAt,
		DurationSeconds: rec.DurationSeconds,
		Progress:        rec.Progress,
		PlaybackKey:     rec.PlaybackKey,
		PlaybackBytes:   rec.PlaybackBytes,
		Peaks:           nonNil(rec.Peaks),
		ModelPreset:     rec.ModelPreset,
	})
	if err != nil {
		return domain.Recording{}, notFound(err)
	}
	return toRecording(row), nil
}

func (r *Recordings) DeleteRecording(ctx context.Context, userID, id uuid.UUID) error {
	return r.tx(ctx, func(t *Recordings) error {
		if err := t.q.DeleteUploadsForRecording(ctx, db.DeleteUploadsForRecordingParams{RecordingID: id, UserID: userID}); err != nil {
			return err
		}
		n, err := t.q.DeleteRecording(ctx, db.DeleteRecordingParams{ID: id, UserID: userID})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

func (r *Recordings) EnqueueEvent(ctx context.Context, topic string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return r.q.InsertOutbox(ctx, db.InsertOutboxParams{Topic: topic, Payload: body})
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (r *Recordings) LockStalledRecordings(ctx context.Context, status domain.RecordingStatus, before time.Time, limit int) ([]domain.Recording, error) {
	rows, err := r.q.LockStalledRecordings(ctx, db.LockStalledRecordingsParams{
		Status: string(status), Before: before, RowLimit: int32(min(limit, 1000)), //nolint:gosec // ограничено выше
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Recording, len(rows))
	for i, row := range rows {
		out[i] = toRecording(row)
	}
	return out, nil
}

// ─── расшифровки

type segmentJSON struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

func (r *Recordings) SaveTranscript(ctx context.Context, t domain.Transcript) error {
	segs := make([]segmentJSON, len(t.Segments))
	for i, s := range t.Segments {
		segs[i] = segmentJSON(s)
	}
	body, err := json.Marshal(segs)
	if err != nil {
		return fmt.Errorf("encode segments: %w", err)
	}
	return r.q.UpsertTranscript(ctx, db.UpsertTranscriptParams{
		RecordingID: t.RecordingID, Text: t.Text, Language: t.Language, Model: t.Model, Segments: body, S3Key: t.S3Key,
	})
}

func (r *Recordings) GetTranscript(ctx context.Context, recordingID uuid.UUID) (domain.Transcript, error) {
	row, err := r.q.GetTranscript(ctx, recordingID)
	if err != nil {
		return domain.Transcript{}, notFound(err)
	}
	var segs []segmentJSON
	if err := json.Unmarshal(row.Segments, &segs); err != nil {
		return domain.Transcript{}, fmt.Errorf("decode segments: %w", err)
	}
	out := domain.Transcript{
		RecordingID: row.RecordingID, Text: row.Text, Language: row.Language, Model: row.Model,
		Segments: make([]domain.Segment, len(segs)), S3Key: row.S3Key, CreatedAt: row.CreatedAt,
	}
	for i, s := range segs {
		out.Segments[i] = domain.Segment(s)
	}
	return out, nil
}

func (r *Recordings) UserTimezone(ctx context.Context, userID uuid.UUID) (string, error) {
	tz, err := r.q.UserTimezone(ctx, userID)
	return tz, notFound(err)
}

func (r *Recordings) RecordingExtras(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]domain.RecordingExtras, error) {
	out := map[uuid.UUID]domain.RecordingExtras{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.RecordingExtras(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		preview := row.SummaryPreview
		out[row.ID] = domain.RecordingExtras{SummaryPreview: &preview, Suggested: int(row.Suggested), Accepted: int(row.Accepted)}
	}
	return out, nil
}

// ─── разборы, задачи, идеи

func (r *Recordings) SaveAnalysis(ctx context.Context, userID uuid.UUID, a domain.Analysis) error {
	keyPoints, err := json.Marshal(nonNil(a.KeyPoints))
	if err != nil {
		return err
	}
	uncertainties, err := json.Marshal(nonNil(a.Uncertainties))
	if err != nil {
		return err
	}
	return r.tx(ctx, func(t *Recordings) error {
		if err := t.q.UpsertAnalysis(ctx, db.UpsertAnalysisParams{
			RecordingID: a.RecordingID, Title: a.Title, Category: a.Category, Summary: a.Summary,
			KeyPoints: keyPoints, Uncertainties: uncertainties, Model: a.Model, ModelPreset: a.ModelPreset, CreatedAt: a.CreatedAt,
		}); err != nil {
			return err
		}
		if err := t.q.DeleteRecordingIdeas(ctx, a.RecordingID); err != nil {
			return err
		}
		// Порядок как у задач: created_at убывает по порядку в разборе.
		for i, text := range a.Ideas {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if err := t.q.InsertIdea(ctx, db.InsertIdeaParams{
				ID: id, RecordingID: a.RecordingID, UserID: userID, Text: text, CreatedAt: a.CreatedAt.Add(-time.Duration(i) * time.Microsecond),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Recordings) GetAnalysis(ctx context.Context, recordingID uuid.UUID) (domain.Analysis, error) {
	row, err := r.q.GetAnalysis(ctx, recordingID)
	if err != nil {
		return domain.Analysis{}, notFound(err)
	}
	a := domain.Analysis{
		RecordingID: row.RecordingID, Title: row.Title, Category: row.Category, Summary: row.Summary,
		Model: row.Model, ModelPreset: row.ModelPreset, CreatedAt: row.CreatedAt,
	}
	if err := json.Unmarshal(row.KeyPoints, &a.KeyPoints); err != nil {
		return domain.Analysis{}, fmt.Errorf("decode key points: %w", err)
	}
	if err := json.Unmarshal(row.Uncertainties, &a.Uncertainties); err != nil {
		return domain.Analysis{}, fmt.Errorf("decode uncertainties: %w", err)
	}
	if a.Ideas, err = r.q.RecordingIdeas(ctx, recordingID); err != nil {
		return domain.Analysis{}, err
	}
	a.KeyPoints, a.Uncertainties, a.Ideas = nonNil(a.KeyPoints), nonNil(a.Uncertainties), nonNil(a.Ideas)
	return a, nil
}

func toTask(t db.Task, recordingTitle string) domain.Task {
	return domain.Task{
		ID: t.ID, RecordingID: t.RecordingID, UserID: t.UserID, RecordingTitle: recordingTitle,
		Text: t.Text, Evidence: t.Evidence, DueHint: t.DueHint, DueAt: t.DueAt, DueHasTime: t.DueHasTime,
		SegmentStart: t.SegmentStart, Status: domain.TaskStatus(t.Status), Edited: t.Edited,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

func (r *Recordings) RecordingTasks(ctx context.Context, recordingID uuid.UUID, forUpdate bool) ([]domain.Task, error) {
	var (
		rows []db.Task
		err  error
	)
	if forUpdate {
		rows, err = r.q.RecordingTasksForUpdate(ctx, recordingID)
	} else {
		rows, err = r.q.RecordingTasks(ctx, recordingID)
	}
	if err != nil {
		return nil, err
	}
	out := make([]domain.Task, len(rows))
	for i, row := range rows {
		out[i] = toTask(row, "")
	}
	return out, nil
}

func (r *Recordings) DeleteTasks(ctx context.Context, ids []uuid.UUID) error {
	return r.q.DeleteTasks(ctx, ids)
}

func (r *Recordings) InsertTasks(ctx context.Context, tasks []domain.Task) error {
	return r.tx(ctx, func(t *Recordings) error {
		for _, task := range tasks {
			if err := t.q.InsertTask(ctx, db.InsertTaskParams{
				ID: task.ID, RecordingID: task.RecordingID, UserID: task.UserID, Text: task.Text, Evidence: task.Evidence,
				DueHint: task.DueHint, DueAt: task.DueAt, DueHasTime: task.DueHasTime, SegmentStart: task.SegmentStart,
				CreatedAt: task.CreatedAt,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Recordings) ListTasks(ctx context.Context, f usecase.TaskFilter) ([]domain.Task, error) {
	p := db.ListTasksParams{
		UserID: f.UserID, RecordingID: f.RecordingID, DueFrom: f.DueFrom, DueTo: f.DueTo,
		RowLimit: int32(min(f.Limit, 100)), //nolint:gosec // ограничено выше
	}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	if f.After != nil {
		p.CursorCreatedAt, p.CursorID = &f.After.CreatedAt, &f.After.ID
	}
	rows, err := r.q.ListTasks(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Task, len(rows))
	for i, row := range rows {
		out[i] = toTask(db.Task{
			ID: row.ID, RecordingID: row.RecordingID, UserID: row.UserID, Text: row.Text, Evidence: row.Evidence,
			DueHint: row.DueHint, DueAt: row.DueAt, DueHasTime: row.DueHasTime, SegmentStart: row.SegmentStart,
			Status: row.Status, Edited: row.Edited, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}, row.RecordingTitle)
	}
	return out, nil
}

func (r *Recordings) GetTaskForUpdate(ctx context.Context, userID, id uuid.UUID) (domain.Task, error) {
	row, err := r.q.GetTaskForUpdate(ctx, db.GetTaskForUpdateParams{ID: id, UserID: userID})
	if err != nil {
		return domain.Task{}, notFound(err)
	}
	return toTask(db.Task{
		ID: row.ID, RecordingID: row.RecordingID, UserID: row.UserID, Text: row.Text, Evidence: row.Evidence,
		DueHint: row.DueHint, DueAt: row.DueAt, DueHasTime: row.DueHasTime, SegmentStart: row.SegmentStart,
		Status: row.Status, Edited: row.Edited, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}, row.RecordingTitle), nil
}

func (r *Recordings) SaveTask(ctx context.Context, t domain.Task) (domain.Task, error) {
	updated, err := r.q.SaveTask(ctx, db.SaveTaskParams{
		ID: t.ID, Text: t.Text, DueHint: t.DueHint, DueAt: t.DueAt, DueHasTime: t.DueHasTime,
		Status: string(t.Status), Edited: t.Edited,
	})
	if err != nil {
		return domain.Task{}, notFound(err)
	}
	t.UpdatedAt = updated
	return t, nil
}

func (r *Recordings) ListIdeas(ctx context.Context, f usecase.IdeaFilter) ([]domain.Idea, error) {
	p := db.ListIdeasParams{UserID: f.UserID, RowLimit: int32(min(f.Limit, 100))} //nolint:gosec // ограничено выше
	if f.After != nil {
		p.CursorCreatedAt, p.CursorID = &f.After.CreatedAt, &f.After.ID
	}
	rows, err := r.q.ListIdeas(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Idea, len(rows))
	for i, row := range rows {
		out[i] = domain.Idea{ID: row.ID, RecordingID: row.RecordingID, RecordingTitle: row.RecordingTitle, Text: row.Text, CreatedAt: row.CreatedAt}
	}
	return out, nil
}

// ─── inbox

func (r *Recordings) MarkProcessed(ctx context.Context, messageID, topic string) (bool, error) {
	n, err := r.q.InsertInbox(ctx, db.InsertInboxParams{MessageID: messageID, Topic: topic})
	return n == 1, err
}

func (r *Recordings) DeleteProcessed(ctx context.Context, before time.Time) (int64, error) {
	return r.q.DeleteOldInbox(ctx, before)
}

// ─── outbox

type outboxTx struct{ *Recordings }

func (r *Recordings) outboxInTx(ctx context.Context, fn func(usecase.OutboxStore) error) error {
	return r.tx(ctx, func(t *Recordings) error { return fn(outboxTx{t}) })
}

// Outbox возвращает то же хранилище в роли usecase.OutboxStore.
func (r *Recordings) Outbox() usecase.OutboxStore { return outboxTx{r} }

func (o outboxTx) InTx(ctx context.Context, fn func(usecase.OutboxStore) error) error {
	return o.outboxInTx(ctx, fn)
}

func (r *Recordings) LockUnpublished(ctx context.Context, limit int) ([]usecase.OutboxMessage, error) {
	rows, err := r.q.LockUnpublishedOutbox(ctx, int32(min(limit, 1000))) //nolint:gosec // ограничено выше
	if err != nil {
		return nil, err
	}
	out := make([]usecase.OutboxMessage, len(rows))
	for i, m := range rows {
		out[i] = usecase.OutboxMessage{ID: m.ID, Topic: m.Topic, Payload: m.Payload}
	}
	return out, nil
}

func (r *Recordings) MarkPublished(ctx context.Context, ids []int64, at time.Time) error {
	return r.q.MarkOutboxPublished(ctx, db.MarkOutboxPublishedParams{Ids: ids, Now: &at})
}

func (r *Recordings) MarkFailed(ctx context.Context, id int64, reason string) error {
	return r.q.MarkOutboxFailed(ctx, db.MarkOutboxFailedParams{ID: id, LastError: &reason})
}

func (r *Recordings) DeletePublished(ctx context.Context, before time.Time) (int64, error) {
	return r.q.DeletePublishedOutbox(ctx, &before)
}
