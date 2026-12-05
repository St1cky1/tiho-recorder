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

// maxTranscriptBytes — предел расшифровки в S3. 45 минут речи — порядка 100 КБ JSON.
const maxTranscriptBytes = 8 << 20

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
	orphan bool // записи уже нет: удалить всё, что pipeline успел положить после её удаления
	stale  bool // результат не принят: удалить файлы этой версии, если запись на них не ссылается
	rec    *domain.Recording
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
			return s.SaveTranscript(ctx, domain.Transcript{
				RecordingID: rec.ID, Text: text, Language: art.Language, Model: art.Model, Segments: art.segments(),
			})
		}
		return nil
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

// FailStalled переводит в ошибку распознавания без признаков жизни дольше timeout.
func (p *Processing) FailStalled(ctx context.Context, timeout time.Duration) (int, error) {
	n := 0
	err := p.store.InTx(ctx, func(s RecordingStore) error {
		recs, err := s.LockStalledTranscriptions(ctx, p.now().UTC().Add(-timeout), 100)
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
