package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// Пределы артефактов в S3. 45 минут речи — порядка 100 КБ JSON расшифровки; разбор много меньше.
const (
	maxTranscriptBytes = 8 << 20
	maxAnalysisBytes   = 2 << 20
)

// Пределы разбора, который api принимает: защита от модели, которая разговорилась.
const (
	maxAnalysisItems = 50
	maxAnalysisText  = 20000
)

// Processing применяет события конвейера к записям. api — единственный владелец базы: pipeline только
// сообщает, что сделал, а решает, принять ли результат, домен записи (по версии и статусу).
type Processing struct {
	store   RecordingStore
	objects ObjectStore
	now     func() time.Time
}

// NewProcessing создаёт сценарии. now == nil — системные часы.
func NewProcessing(store RecordingStore, objects ObjectStore, now func() time.Time) *Processing {
	if now == nil {
		now = time.Now
	}
	return &Processing{store: store, objects: objects, now: now}
}

// ErrBadEvent — событие не разбирается или нарушает контракт: повтор не поможет.
var ErrBadEvent = errors.New("malformed pipeline event")

// STTProgress — распознавание началось или продвинулось.
func (p *Processing) STTProgress(ctx context.Context, ev events.STTProgressEvent) error {
	return p.store.InTx(ctx, func(s RecordingStore) error {
		rec, err := s.GetRecordingForUpdate(ctx, ev.UserID, ev.RecordingID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := rec.TranscriptionProgress(ev.Version, ev.Progress); errors.Is(err, domain.ErrStale) {
			return nil
		} else if err != nil {
			return err
		}
		_, err = s.SaveRecording(ctx, rec)
		return err
	})
}

// outcome — что сделать с файлами в S3 после транзакции.
type outcome struct {
	orphan   bool   // записи уже нет: удалить всё, что pipeline успел положить после её удаления
	stale    bool   // результат не принят: удалить файлы этой версии, если запись на них не ссылается
	staleKey string // результат разбора не принят: удалить только его файл (рядом может лежать принятая расшифровка)
	rec      *domain.Recording
}

// STTCompleted принимает расшифровку. Повтор того же события (messageID) ничего не меняет.
func (p *Processing) STTCompleted(ctx context.Context, messageID string, ev events.STTResult) error {
	if ev.RecordingID == uuid.Nil || ev.UserID == uuid.Nil || ev.Version < 1 ||
		!strings.HasPrefix(ev.TranscriptKey, events.DerivedPrefix(ev.UserID, ev.RecordingID, ev.Version)) ||
		!strings.HasPrefix(ev.PlaybackKey, events.DerivedPrefix(ev.UserID, ev.RecordingID, ev.Version)) {
		return ErrBadEvent
	}
	art, artErr := p.readArtifact(ctx, ev.TranscriptKey)
	if artErr != nil && !errors.Is(artErr, ErrBadEvent) && !errors.Is(artErr, domain.ErrNotFound) {
		return artErr // S3 недоступен: повторить позже
	}

	var out outcome
	err := p.store.InTx(ctx, func(s RecordingStore) error {
		fresh, rec, err := p.begin(ctx, s, messageID, events.STTCompleted, ev.UserID, ev.RecordingID, &out)
		if err != nil || !fresh || rec == nil {
			return err
		}
		if artErr != nil {
			// Файла нет или он битый: результат не восстановить, повтор распознавания — через /retry.
			err = rec.FailTranscription(ev.Version, domain.ErrorInternal)
		} else {
			err = rec.CompleteTranscription(ev.Version, domain.Transcription{
				Language:        art.Language,
				Model:           art.Model,
				DurationSeconds: ev.DurationSeconds,
				Segments:        art.segments(),
				Peaks:           art.Peaks,
				PlaybackKey:     ev.PlaybackKey,
				PlaybackBytes:   ev.PlaybackBytes,
			})
		}
		if errors.Is(err, domain.ErrStale) {
			out.stale = true
			return nil
		}
		if err != nil {
			return err
		}
		saved, err := s.SaveRecording(ctx, *rec)
		if err != nil {
			return err
		}
		out.rec = &saved
		if artErr != nil {
			out.stale = true
			return nil
		}
		if text := domain.TranscriptText(art.segments()); text != "" {
			if err := s.SaveTranscript(ctx, domain.Transcript{
				RecordingID: rec.ID, Text: text, Language: art.Language, Model: art.Model, Segments: art.segments(),
				S3Key: ev.TranscriptKey,
			}); err != nil {
				return err
			}
		}
		if saved.Status != domain.StatusAnalyzing {
			return nil
		}
		return enqueueAnalysis(ctx, s, saved, p.now().UTC())
	})
	if err != nil {
		return err
	}
	return p.cleanup(ctx, out, ev.UserID, ev.RecordingID, ev.Version)
}

// STTFailed — распознать не удалось окончательно.
func (p *Processing) STTFailed(ctx context.Context, messageID string, ev events.STTFailure) error {
	if ev.RecordingID == uuid.Nil || ev.UserID == uuid.Nil || ev.Version < 1 || ev.Code == "" {
		return ErrBadEvent
	}
	var out outcome
	err := p.store.InTx(ctx, func(s RecordingStore) error {
		fresh, rec, err := p.begin(ctx, s, messageID, events.STTFailed, ev.UserID, ev.RecordingID, &out)
		if err != nil || !fresh || rec == nil {
			return err
		}
		out.stale = true // файлы неудачной попытки (копия для плеера) не нужны в любом случае
		if err := rec.FailTranscription(ev.Version, ev.Code); errors.Is(err, domain.ErrStale) {
			return nil
		} else if err != nil {
			return err
		}
		saved, err := s.SaveRecording(ctx, *rec)
		out.rec = &saved
		return err
	})
	if err != nil {
		return err
	}
	return p.cleanup(ctx, out, ev.UserID, ev.RecordingID, ev.Version)
}

// AnalysisCompleted принимает разбор: запись готова, задачи и идеи заменяются. Повтор события ничего не меняет.
func (p *Processing) AnalysisCompleted(ctx context.Context, messageID string, ev events.AnalysisResult) error {
	if ev.RecordingID == uuid.Nil || ev.UserID == uuid.Nil || ev.Version < 1 ||
		!strings.HasPrefix(ev.AnalysisKey, events.DerivedPrefix(ev.UserID, ev.RecordingID, ev.Version)) {
		return ErrBadEvent
	}
	art, artErr := p.readAnalysis(ctx, ev.AnalysisKey)
	if artErr != nil && !errors.Is(artErr, ErrBadEvent) && !errors.Is(artErr, domain.ErrNotFound) {
		return artErr // S3 недоступен: повторить позже
	}
	now := p.now().UTC().Truncate(time.Microsecond)
	var out outcome
	err := p.store.InTx(ctx, func(s RecordingStore) error {
		fresh, rec, err := p.begin(ctx, s, messageID, events.AnalysisCompleted, ev.UserID, ev.RecordingID, &out)
		if err != nil || !fresh || rec == nil {
			return err
		}
		a := domain.Analysis{
			RecordingID: rec.ID, Title: clip(art.Title, 180), Category: art.Category, Summary: clip(art.Summary, maxAnalysisText),
			KeyPoints: clipAll(art.KeyPoints), Ideas: clipAll(art.Ideas), Uncertainties: clipAll(art.Uncertainties),
			Model: clip(art.Model, 200), ModelPreset: rec.ModelPreset, CreatedAt: now,
		}
		if artErr != nil {
			err = rec.FailAnalysis(ev.Version, domain.ErrorInternal) // файла нет или он битый: повтор — через /retry
		} else {
			err = rec.CompleteAnalysis(ev.Version, a)
		}
		if errors.Is(err, domain.ErrStale) {
			out.staleKey = ev.AnalysisKey
			return nil
		}
		if err != nil {
			return err
		}
		saved, err := s.SaveRecording(ctx, *rec)
		if err != nil || artErr != nil {
			return err
		}
		if err := s.SaveAnalysis(ctx, rec.UserID, a); err != nil {
			return err
		}
		return p.replaceTasks(ctx, s, saved, art.Tasks, now)
	})
	if err != nil {
		return err
	}
	return p.cleanup(ctx, out, ev.UserID, ev.RecordingID, ev.Version)
}

// replaceTasks заменяет нетронутые предложенные задачи записи задачами нового разбора.
func (p *Processing) replaceTasks(ctx context.Context, s RecordingStore, rec domain.Recording, items []events.AnalysisTask, now time.Time) error {
	if len(items) > maxAnalysisItems {
		items = items[:maxAnalysisItems]
	}
	proposed, err := proposedTasks(rec, items, now)
	if err != nil {
		return err
	}
	existing, err := s.RecordingTasks(ctx, rec.ID, true)
	if err != nil {
		return err
	}
	drop, add := domain.MergeTasks(existing, proposed)
	if len(drop) > 0 {
		if err := s.DeleteTasks(ctx, drop); err != nil {
			return err
		}
	}
	if len(add) == 0 {
		return nil
	}
	return s.InsertTasks(ctx, add)
}

// AnalysisFailed — разобрать не удалось окончательно. Расшифровка остаётся.
func (p *Processing) AnalysisFailed(ctx context.Context, messageID string, ev events.AnalysisFailure) error {
	if ev.RecordingID == uuid.Nil || ev.UserID == uuid.Nil || ev.Version < 1 || ev.Code == "" {
		return ErrBadEvent
	}
	var out outcome
	return p.store.InTx(ctx, func(s RecordingStore) error {
		fresh, rec, err := p.begin(ctx, s, messageID, events.AnalysisFailed, ev.UserID, ev.RecordingID, &out)
		if err != nil || !fresh || rec == nil {
			return err
		}
		if err := rec.FailAnalysis(ev.Version, ev.Code); errors.Is(err, domain.ErrStale) {
			return nil
		} else if err != nil {
			return err
		}
		_, err = s.SaveRecording(ctx, *rec)
		return err
	})
}

// begin отмечает событие в inbox и блокирует запись. fresh=false — событие уже обработано;
// rec=nil — записи нет (удалена навсегда).
func (p *Processing) begin(ctx context.Context, s RecordingStore, messageID, topic string, userID, recID uuid.UUID, out *outcome) (bool, *domain.Recording, error) {
	fresh, err := s.MarkProcessed(ctx, messageID, topic)
	if err != nil || !fresh {
		return false, nil, err
	}
	rec, err := s.GetRecordingForUpdate(ctx, userID, recID)
	if errors.Is(err, domain.ErrNotFound) {
		out.orphan = true
		return true, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	out.rec = &rec
	return true, &rec, nil
}

// cleanup удаляет файлы, которые pipeline положил зря. Сбой S3 здесь не повод повторять событие:
// база уже изменена, а файлы удалятся вместе с записью.
func (p *Processing) cleanup(ctx context.Context, out outcome, userID, recID uuid.UUID, version int) error {
	switch {
	case out.orphan:
		_ = p.objects.DeletePrefix(ctx, events.RecordingPrefix(userID, recID))
	case out.staleKey != "":
		_ = p.objects.DeleteObject(ctx, out.staleKey)
	case out.stale:
		prefix := events.DerivedPrefix(userID, recID, version)
		if out.rec != nil && out.rec.PlaybackKey != nil && strings.HasPrefix(*out.rec.PlaybackKey, prefix) {
			return nil // на эти файлы ссылается принятый результат
		}
		_ = p.objects.DeletePrefix(ctx, prefix)
	}
	return nil
}

type artifact struct{ events.TranscriptArtifact }

func (a artifact) segments() []domain.Segment {
	out := make([]domain.Segment, len(a.Segments))
	for i, s := range a.Segments {
		out[i] = domain.Segment{Start: s.Start, End: s.End, Text: s.Text}
	}
	return out
}

func (p *Processing) readArtifact(ctx context.Context, key string) (artifact, error) {
	data, err := p.objects.Read(ctx, key, maxTranscriptBytes)
	if err != nil {
		return artifact{}, err
	}
	var a artifact
	if err := json.Unmarshal(data, &a.TranscriptArtifact); err != nil {
		return artifact{}, fmt.Errorf("%w: transcript is not valid JSON", ErrBadEvent)
	}
	if len(a.Peaks) > 80 {
		a.Peaks = a.Peaks[:80]
	}
	return a, nil
}

func (p *Processing) readAnalysis(ctx context.Context, key string) (events.AnalysisArtifact, error) {
	data, err := p.objects.Read(ctx, key, maxAnalysisBytes)
	if err != nil {
		return events.AnalysisArtifact{}, err
	}
	var a events.AnalysisArtifact
	if err := json.Unmarshal(data, &a); err != nil {
		return events.AnalysisArtifact{}, fmt.Errorf("%w: analysis is not valid JSON", ErrBadEvent)
	}
	return a, nil
}

// clipAll — непустые строки списка, не больше maxAnalysisItems, каждая не длиннее 4000 символов.
func clipAll(items []string) []string {
	out := make([]string, 0, min(len(items), maxAnalysisItems))
	for _, it := range items {
		if c := clip(it, 4000); c != "" && len(out) < maxAnalysisItems {
			out = append(out, c)
		}
	}
	return out
}

// FailStalled переводит в ошибку распознавания без признаков жизни дольше sttTimeout и разборы — дольше
// analysisTimeout (разбор длинной встречи на CPU идёт дольше распознавания).
func (p *Processing) FailStalled(ctx context.Context, sttTimeout, analysisTimeout time.Duration) (int, error) {
	stt, err := p.failStalled(ctx, domain.StatusTranscribing, sttTimeout)
	if err != nil {
		return stt, err
	}
	analysis, err := p.failStalled(ctx, domain.StatusAnalyzing, analysisTimeout)
	return stt + analysis, err
}

func (p *Processing) failStalled(ctx context.Context, status domain.RecordingStatus, timeout time.Duration) (int, error) {
	n := 0
	err := p.store.InTx(ctx, func(s RecordingStore) error {
		recs, err := s.LockStalledRecordings(ctx, status, p.now().UTC().Add(-timeout), 100)
		if err != nil {
			return err
		}

		for _, rec := range recs {
			if err := rec.Stall(); err != nil {
				continue
			}
			if _, err := s.SaveRecording(ctx, rec); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// Cleanup удаляет отметки inbox старше недели: повтор события позже не приходит.
func (p *Processing) Cleanup(ctx context.Context) (int64, error) {
	return p.store.DeleteProcessed(ctx, p.now().UTC().Add(-7*24*time.Hour))
}
