package usecase

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// RecordingsConfig — настройки загрузок и записей.
type RecordingsConfig struct {
	Limits       domain.UploadLimits
	ModelPresets []string
	UploadTTL    time.Duration // сколько живёт незавершённая загрузка
	PartURLTTL   time.Duration // срок подписанных URL частей
	GetURLTTL    time.Duration // срок ссылки на скачивание исходника
}

// Recordings — загрузка аудио в S3 и архив записей.
type Recordings struct {
	store   RecordingStore
	objects ObjectStore
	cfg     RecordingsConfig
	now     func() time.Time
}

// NewRecordings создаёт сценарии. now == nil — системные часы.
func NewRecordings(store RecordingStore, objects ObjectStore, cfg RecordingsConfig, now func() time.Time) *Recordings {
	if now == nil {
		now = time.Now
	}
	return &Recordings{store: store, objects: objects, cfg: cfg, now: now}
}

func (r *Recordings) clock() time.Time { return r.now().UTC().Truncate(time.Microsecond) }

// objectPrefix — все файлы записи: исходник и то, что сделал pipeline. Имени файла пользователя в ключе нет.
func objectPrefix(userID, recordingID uuid.UUID) string {
	return events.RecordingPrefix(userID, recordingID)
}

// UploadView — загрузка, как её видит клиент.
type UploadView struct {
	Upload       domain.Upload
	Status       domain.UploadStatus // с учётом истечения срока
	Parts        []PartURL           // только для открытой загрузки
	URLsExpireAt *time.Time
	Recording    *domain.Recording // для завершённой
}

// PartURL — подписанный URL части.
type PartURL struct {
	Number   int
	URL      string
	Uploaded bool
}

// CreateUpload начинает загрузку. Повтор с тем же ключом возвращает ту же загрузку (created=false);
// файл с уже известным sha256 не загружается заново: загрузка сразу завершена с duplicate.
func (r *Recordings) CreateUpload(ctx context.Context, p domain.Principal, key uuid.UUID, req domain.UploadRequest) (UploadView, bool, error) {
	spec, err := domain.ParseUpload(req, r.cfg.Limits, r.cfg.ModelPresets)
	if err != nil {
		return UploadView{}, false, err
	}
	if u, ok, err := r.store.UploadByKey(ctx, p.UserID, key); err != nil {
		return UploadView{}, false, err
	} else if ok {
		v, err := r.view(ctx, u)
		return v, false, err
	}

	preset := ""
	if spec.ModelPreset != nil {
		preset = *spec.ModelPreset
	} else if preset, err = r.store.UserDefaultPreset(ctx, p.UserID); err != nil {
		return UploadView{}, false, err
	}
	now := r.clock()
	u := domain.Upload{
		UserID:          p.UserID,
		IdempotencyKey:  key,
		Filename:        spec.Filename,
		ContentType:     spec.ContentType,
		Bytes:           spec.Bytes,
		PartSize:        domain.PartSizeFor(spec.Bytes),
		SHA256:          spec.SHA256,
		DurationSeconds: spec.DurationSeconds,
		RecordedAt:      spec.RecordedAt,
		Source:          spec.Source,
		ModelPreset:     preset,
		Status:          domain.UploadOpen,
		CreatedAt:       now,
		ExpiresAt:       now.Add(r.cfg.UploadTTL),
	}

	if spec.SHA256 != nil {
		existing, err := r.store.FindRecordingBySHA256(ctx, p.UserID, spec.SHA256)
		switch {
		case err == nil:
			u.RecordingID, u.Duplicate, u.Status, u.ClosedAt = existing.ID, true, domain.UploadCompleted, &now
			return r.insertUpload(ctx, u, nil)
		case !errors.Is(err, domain.ErrNotFound):
			return UploadView{}, false, err
		}
	}

	recID, err := uuid.NewV7()
	if err != nil {
		return UploadView{}, false, err
	}
	u.RecordingID = recID
	u.S3Key = objectPrefix(p.UserID, recID) + "original"
	if u.S3UploadID, err = r.objects.CreateMultipart(ctx, u.S3Key, u.ContentType); err != nil {
		return UploadView{}, false, fmt.Errorf("create multipart: %w", err)
	}
	return r.insertUpload(ctx, u, func() { _ = r.objects.AbortMultipart(context.WithoutCancel(ctx), u.S3Key, u.S3UploadID) })
}

// insertUpload сохраняет загрузку; при гонке двух запросов с одним ключом побеждает первый,
// а лишняя multipart-загрузка в S3 отменяется через undo.
func (r *Recordings) insertUpload(ctx context.Context, u domain.Upload, undo func()) (UploadView, bool, error) {
	saved, created, err := r.store.CreateUpload(ctx, u)
	if err != nil {
		if undo != nil {
			undo()
		}
		return UploadView{}, false, err
	}
	if !created {
		if undo != nil {
			undo()
		}
		var ok bool
		if saved, ok, err = r.store.UploadByKey(ctx, u.UserID, u.IdempotencyKey); err != nil || !ok {
			return UploadView{}, false, errors.Join(errors.New("upload vanished after idempotency conflict"), err)
		}
	}
	v, err := r.view(ctx, saved)
	return v, created, err
}

// view дополняет загрузку тем, что нужно клиенту: свежие URL частей или готовую запись.
func (r *Recordings) view(ctx context.Context, u domain.Upload) (UploadView, error) {
	v := UploadView{Upload: u, Status: u.Status}
	now := r.clock()
	switch {
	case u.Status == domain.UploadOpen && !now.Before(u.ExpiresAt):
		v.Status = domain.UploadAborted
	case u.Status == domain.UploadOpen:
		uploaded := map[int]bool{}
		parts, err := r.objects.ListParts(ctx, u.S3Key, u.S3UploadID)
		if err != nil && !errors.Is(err, ErrNoSuchUpload) {
			return UploadView{}, fmt.Errorf("list parts: %w", err)
		}
		for _, p := range parts {
			uploaded[p.Number] = true
		}
		expires := now.Add(r.cfg.PartURLTTL)
		v.URLsExpireAt = &expires
		for n := 1; n <= u.Parts(); n++ {
			url, err := r.objects.PresignPart(ctx, u.S3Key, u.S3UploadID, n, r.cfg.PartURLTTL)
			if err != nil {
				return UploadView{}, fmt.Errorf("presign part: %w", err)
			}
			v.Parts = append(v.Parts, PartURL{Number: n, URL: url, Uploaded: uploaded[n]})
		}
	case u.Status == domain.UploadCompleted:
		rec, err := r.store.GetRecording(ctx, u.UserID, u.RecordingID)
		switch {
		case err == nil:
			v.Recording = &rec
		case !errors.Is(err, domain.ErrNotFound): // запись удалили навсегда — загрузка остаётся без неё
			return UploadView{}, err
		}
	}
	return v, nil
}

// GetUpload — состояние загрузки для докачки.
func (r *Recordings) GetUpload(ctx context.Context, p domain.Principal, id uuid.UUID) (UploadView, error) {
	u, ok, err := r.store.GetUpload(ctx, p.UserID, id)
	if err != nil {
		return UploadView{}, err
	}
	if !ok {
		return UploadView{}, domain.ErrNotFound
	}
	return r.view(ctx, u)
}

// AbortUpload отменяет незавершённую загрузку и удаляет принятые части.
func (r *Recordings) AbortUpload(ctx context.Context, p domain.Principal, id uuid.UUID) error {
	return r.store.InTx(ctx, func(s RecordingStore) error {
		u, ok, err := s.GetUploadForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotFound
		}
		if u.Status != domain.UploadOpen {
			return domain.ErrUploadClosed
		}
		if err := r.objects.AbortMultipart(ctx, u.S3Key, u.S3UploadID); err != nil && !errors.Is(err, ErrNoSuchUpload) {
			return fmt.Errorf("abort multipart: %w", err)
		}
		return s.CloseUpload(ctx, u.ID, domain.UploadAborted, u.RecordingID, false, r.clock())
	})
}

// CompleteUpload собирает файл из частей, создаёт запись в queued и ставит событие stt.requested в outbox.
// Повтор после успеха возвращает ту же запись (created=false).
func (r *Recordings) CompleteUpload(ctx context.Context, p domain.Principal, id uuid.UUID) (UploadView, bool, error) {
	var (
		result  domain.Upload
		created bool
	)
	err := r.store.InTx(ctx, func(s RecordingStore) error {
		u, ok, err := s.GetUploadForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotFound
		}
		result = u
		switch {
		case u.Status == domain.UploadCompleted:
			return nil
		case u.Status == domain.UploadAborted, !r.clock().Before(u.ExpiresAt):
			return domain.ErrUploadClosed
		}
		if err := r.assemble(ctx, u); err != nil {
			return err
		}

		now := r.clock()
		recID, duplicate := u.RecordingID, false
		if u.SHA256 != nil {
			// Тот же файл успели загрузить параллельно: оставляем первую запись, лишний объект удаляем.
			if existing, err := s.FindRecordingBySHA256(ctx, u.UserID, u.SHA256); err == nil {
				if err := r.objects.DeletePrefix(ctx, objectPrefix(u.UserID, u.RecordingID)); err != nil {
					return fmt.Errorf("delete duplicate object: %w", err)
				}
				recID, duplicate = existing.ID, true
			} else if !errors.Is(err, domain.ErrNotFound) {
				return err
			}
		}
		if !duplicate {
			rec, err := s.CreateRecording(ctx, domain.Recording{
				ID:              u.RecordingID,
				UserID:          u.UserID,
				Status:          domain.StatusQueued,
				Version:         1,
				Title:           domain.TitleFromFilename(u.Filename),
				Source:          u.Source,
				Filename:        u.Filename,
				ContentType:     u.ContentType,
				Bytes:           u.Bytes,
				DurationSeconds: u.DurationSeconds,
				RecordedAt:      u.RecordedAt,
				ModelPreset:     u.ModelPreset,
				S3Key:           u.S3Key,
			}, u.SHA256)
			if err != nil {
				return err
			}
			if err := s.EnqueueEvent(ctx, events.STTRequested, sttRequest(rec, now)); err != nil {
				return err
			}
		}
		if err := s.CloseUpload(ctx, u.ID, domain.UploadCompleted, recID, duplicate, now); err != nil {
			return err
		}
		result.Status, result.RecordingID, result.Duplicate, result.ClosedAt = domain.UploadCompleted, recID, duplicate, &now
		created = true
		return nil
	})
	if err != nil {
		return UploadView{}, false, err
	}
	v, err := r.view(ctx, result)
	return v, created, err
}

// assemble проверяет, что S3 принял все части нужного размера, и собирает объект.
// Если объект уже собран (повтор после сбоя между S3 и базой), только сверяет размер.
func (r *Recordings) assemble(ctx context.Context, u domain.Upload) error {
	parts, err := r.objects.ListParts(ctx, u.S3Key, u.S3UploadID)
	if errors.Is(err, ErrNoSuchUpload) {
		size, err := r.objects.ObjectSize(ctx, u.S3Key)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrUploadClosed
		}
		if err != nil {
			return err
		}
		if size != u.Bytes {
			return domain.ErrUploadIncomplete
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("list parts: %w", err)
	}
	want := u.Parts()
	if len(parts) != want {
		return domain.ErrUploadIncomplete
	}
	var total int64
	for i, p := range parts {
		if p.Number != i+1 || (p.Number < want && p.Size != u.PartSize) {
			return domain.ErrUploadIncomplete
		}
		total += p.Size
	}
	if total != u.Bytes {
		return domain.ErrUploadIncomplete
	}
	if err := r.objects.CompleteMultipart(ctx, u.S3Key, u.S3UploadID, parts); err != nil {
		return fmt.Errorf("complete multipart: %w", err)
	}
	return nil
}

func sttRequest(rec domain.Recording, now time.Time) events.STTRequest {
	return events.STTRequest{
		RecordingID: rec.ID,
		UserID:      rec.UserID,
		Version:     rec.Version,
		S3Key:       rec.S3Key,
		ContentType: rec.ContentType,
		ModelPreset: rec.ModelPreset,
		RequestedAt: now,
	}
}

// ListInput — фильтры архива из запроса.
type ListInput struct {
	Trash        bool
	UpdatedSince *time.Time
	Category     *string
	Favorite     *bool
	Status       *string
	Query        *string
	Cursor       *string
	Limit        *int
}

// RecordingPage — страница архива.
type RecordingPage struct {
	Items      []domain.Recording
	Extras     map[uuid.UUID]domain.RecordingExtras // выжимка и счётчики задач; записей без разбора нет
	NextCursor *string
	// ServerTime — передать как updated_since в следующем опросе. Сдвинуто назад на запас, чтобы не потерять
	// изменения из транзакций, начатых раньше запроса; клиент может получить повторы и сверяет их по id и version.
	ServerTime time.Time
}

const pollOverlap = 30 * time.Second

// List — страница архива пользователя.
func (r *Recordings) List(ctx context.Context, p domain.Principal, in ListInput) (RecordingPage, error) {
	f := RecordingFilter{UserID: p.UserID, Trash: in.Trash, UpdatedSince: in.UpdatedSince, Category: in.Category, Favorite: in.Favorite, Limit: 50}
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > 100 {
			return RecordingPage{}, &domain.ValidationError{Field: "limit", Message: "must be 1 to 100"}
		}
		f.Limit = *in.Limit
	}
	if in.Status != nil {
		st, err := domain.ParseRecordingStatus(*in.Status)
		if err != nil {
			return RecordingPage{}, err
		}
		f.Status = &st
	}
	if in.Query != nil {
		if q := strings.TrimSpace(*in.Query); q != "" {
			f.Query = &q
		}
	}
	if in.Cursor != nil {
		c, err := decodeCursor(*in.Cursor)
		if err != nil {
			return RecordingPage{}, err
		}
		f.After = &c
	}
	serverTime := r.clock().Add(-pollOverlap)
	items, err := r.store.ListRecordings(ctx, f)
	if err != nil {
		return RecordingPage{}, err
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	extras, err := r.store.RecordingExtras(ctx, ids)
	if err != nil {
		return RecordingPage{}, err
	}
	page := RecordingPage{Items: items, Extras: extras, ServerTime: serverTime}
	if len(items) == f.Limit {
		last := items[len(items)-1]
		c := encodeCursor(RecordingCursor{CreatedAt: last.CreatedAt, ID: last.ID})
		page.NextCursor = &c
	}
	return page, nil
}

func encodeCursor(c RecordingCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(c.CreatedAt.UnixMicro(), 10) + "_" + c.ID.String()))
}

func decodeCursor(s string) (RecordingCursor, error) {
	bad := &domain.ValidationError{Field: "cursor", Message: "invalid cursor"}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return RecordingCursor{}, bad
	}
	ts, id, ok := strings.Cut(string(raw), "_")
	if !ok {
		return RecordingCursor{}, bad
	}
	micros, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return RecordingCursor{}, bad
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return RecordingCursor{}, bad
	}
	return RecordingCursor{CreatedAt: time.UnixMicro(micros).UTC(), ID: uid}, nil
}

// Get — запись пользователя с расшифровкой; чужая даёт ErrNotFound.
func (r *Recordings) Get(ctx context.Context, p domain.Principal, id uuid.UUID) (domain.RecordingDetail, error) {
	rec, err := r.store.GetRecording(ctx, p.UserID, id)
	if err != nil {
		return domain.RecordingDetail{}, err
	}
	return r.detail(ctx, rec)
}

func (r *Recordings) detail(ctx context.Context, rec domain.Recording) (domain.RecordingDetail, error) {
	return loadDetail(ctx, r.store, rec)
}

// change применяет fn к записи под блокировкой строки и сохраняет результат.
func (r *Recordings) change(ctx context.Context, p domain.Principal, id uuid.UUID, fn func(s RecordingStore, rec *domain.Recording) error) (domain.RecordingDetail, error) {
	var out domain.Recording
	err := r.store.InTx(ctx, func(s RecordingStore) error {
		rec, err := s.GetRecordingForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if err := fn(s, &rec); err != nil {
			return err
		}
		out, err = s.SaveRecording(ctx, rec)
		return err
	})
	if err != nil {
		return domain.RecordingDetail{}, err
	}
	return r.detail(ctx, out)
}

// Patch — ручные название, категория, избранное.
func (r *Recordings) Patch(ctx context.Context, p domain.Principal, id uuid.UUID, patch domain.RecordingPatch) (domain.RecordingDetail, error) {
	return r.change(ctx, p, id, func(_ RecordingStore, rec *domain.Recording) error { return rec.Apply(patch) })
}

// Trash — в корзину; активная обработка отменяется.
func (r *Recordings) Trash(ctx context.Context, p domain.Principal, id uuid.UUID) (domain.RecordingDetail, error) {
	return r.change(ctx, p, id, func(_ RecordingStore, rec *domain.Recording) error { return rec.Trash(r.clock()) })
}

// Restore — из корзины.
func (r *Recordings) Restore(ctx context.Context, p domain.Principal, id uuid.UUID) (domain.RecordingDetail, error) {
	return r.change(ctx, p, id, func(_ RecordingStore, rec *domain.Recording) error { return rec.Restore() })
}

// Cancel — остановить обработку.
func (r *Recordings) Cancel(ctx context.Context, p domain.Principal, id uuid.UUID) (domain.RecordingDetail, error) {
	return r.change(ctx, p, id, func(_ RecordingStore, rec *domain.Recording) error { return rec.Cancel() })
}

// Retry — повторить обработку после ошибки или отмены. С готовой расшифровкой повторяется только разбор.
// Событие уходит в outbox в той же транзакции.
func (r *Recordings) Retry(ctx context.Context, p domain.Principal, id uuid.UUID) (domain.RecordingDetail, error) {
	var out domain.Recording
	err := r.store.InTx(ctx, func(s RecordingStore) error {
		rec, err := s.GetRecordingForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		_, err = s.GetTranscript(ctx, rec.ID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		hasTranscript := err == nil
		if err := rec.Retry(hasTranscript); err != nil {
			return err
		}
		if out, err = s.SaveRecording(ctx, rec); err != nil {
			return err
		}
		if hasTranscript {
			return enqueueAnalysis(ctx, s, out, r.clock())
		}
		return s.EnqueueEvent(ctx, events.STTRequested, sttRequest(out, r.clock()))
	})
	if err != nil {
		return domain.RecordingDetail{}, err
	}
	return r.detail(ctx, out)
}

// Delete удаляет запись навсегда (только из корзины): файлы в S3, затем запись и всё производное (GDPR).
// Если S3 недоступен, запись остаётся и удаление можно повторить; лишних файлов не остаётся.
func (r *Recordings) Delete(ctx context.Context, p domain.Principal, id uuid.UUID) error {
	rec, err := r.store.GetRecording(ctx, p.UserID, id)
	if err != nil {
		return err
	}
	if err := rec.CheckPurge(); err != nil {
		return err
	}
	if err := r.objects.DeletePrefix(ctx, objectPrefix(rec.UserID, rec.ID)); err != nil {
		return fmt.Errorf("delete objects: %w", err)
	}
	return r.store.DeleteRecording(ctx, p.UserID, id)
}

// OriginalURL — короткоживущая ссылка на исходный файл в S3.
func (r *Recordings) OriginalURL(ctx context.Context, p domain.Principal, id uuid.UUID) (string, error) {
	rec, err := r.store.GetRecording(ctx, p.UserID, id)
	if err != nil {
		return "", err
	}
	return r.objects.PresignGet(ctx, rec.S3Key, rec.Filename, r.cfg.GetURLTTL)
}

// PlaybackFile — копия записи для плеера в S3.
type PlaybackFile struct {
	Key  string
	Size int64
}

// Playback — копия для плеера; ErrNotFound, пока pipeline её не сделал.
func (r *Recordings) Playback(ctx context.Context, p domain.Principal, id uuid.UUID) (PlaybackFile, error) {
	rec, err := r.store.GetRecording(ctx, p.UserID, id)
	if err != nil {
		return PlaybackFile{}, err
	}
	if rec.PlaybackKey == nil || rec.PlaybackBytes == nil {
		return PlaybackFile{}, domain.ErrNotFound
	}
	return PlaybackFile{Key: *rec.PlaybackKey, Size: *rec.PlaybackBytes}, nil
}

// OpenPlayback открывает диапазон копии для плеера (поток из S3; закрывает вызывающий).
func (r *Recordings) OpenPlayback(ctx context.Context, f PlaybackFile, offset, length int64) (io.ReadCloser, error) {
	return r.objects.OpenRange(ctx, f.Key, offset, length)
}

// CleanupUploads отменяет просроченные загрузки (с частями в S3) и удаляет закрытые старше недели.
func (r *Recordings) CleanupUploads(ctx context.Context) (int, error) {
	aborted := 0
	err := r.store.InTx(ctx, func(s RecordingStore) error {
		now := r.clock()
		expired, err := s.LockExpiredUploads(ctx, now, 50)
		if err != nil {
			return err
		}
		for _, u := range expired {
			if err := r.objects.AbortMultipart(ctx, u.S3Key, u.S3UploadID); err != nil && !errors.Is(err, ErrNoSuchUpload) {
				return fmt.Errorf("abort expired upload: %w", err)
			}
			if err := s.CloseUpload(ctx, u.ID, domain.UploadAborted, u.RecordingID, false, now); err != nil {
				return err
			}
			aborted++
		}
		_, err = s.DeleteClosedUploads(ctx, now.Add(-7*24*time.Hour))
		return err
	})
	return aborted, err
}
