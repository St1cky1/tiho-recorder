package domain

import (
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrStale — событие конвейера относится к другой версии записи или к уже пройденному этапу.
// Такое событие подтверждается и отбрасывается: запись отменили, повторили или удалили, пока шла обработка.
var ErrStale = errors.New("pipeline event is stale")

// Коды ошибок обработки (ProcessingError.code контракта).
const (
	ErrorAudioUnreadable = "audio_unreadable"
	ErrorAudioTooLong    = "audio_too_long"
	ErrorNoSpeech        = "no_speech"
	ErrorAnalysisFailed  = "analysis_failed"
	ErrorInternal        = "internal"
)

// processingMessages — тексты для человека. Без данных записи.
var processingMessages = map[string]string{
	ErrorAudioUnreadable: "Не удалось прочитать аудио: файл повреждён или формат не поддерживается.",
	ErrorAudioTooLong:    "Запись длиннее допустимого.",
	ErrorNoSpeech:        "В записи не найдено речи.",
	ErrorAnalysisFailed:  "Не удалось разобрать запись. Расшифровка готова: можно повторить или выбрать другую модель.",
	ErrorInternal:        "Не удалось обработать запись. Попробуй повторить.",
}

// Segment — фрагмент расшифровки с границами в секундах.
type Segment struct {
	Start float64
	End   float64
	Text  string
}

// Transcript — расшифровка записи.
type Transcript struct {
	RecordingID uuid.UUID
	Text        string
	Language    string
	Model       string
	Segments    []Segment
	S3Key       string // TranscriptArtifact в S3: его читает pipeline для разбора
	CreatedAt   time.Time
}

// TranscriptText склеивает сегменты в сплошной текст (для показа и поиска).
func TranscriptText(segments []Segment) string {
	parts := make([]string, 0, len(segments))
	for _, s := range segments {
		if t := strings.TrimSpace(s.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// Transcription — результат распознавания от конвейера.
type Transcription struct {
	Language        string
	Model           string
	DurationSeconds float64
	Segments        []Segment
	Peaks           []float32
	PlaybackKey     string
	PlaybackBytes   int64
}

// RecordingDetail — запись вместе с расшифровкой и разбором (nil, пока их нет) и задачами.
type RecordingDetail struct {
	Recording
	Transcript *Transcript
	Analysis   *Analysis
	Tasks      []Task
}

// PendingPreset — пресет идущего переразбора: прежний разбор ещё показывается.
func (d RecordingDetail) PendingPreset() *string {
	if d.Status != StatusAnalyzing || d.Analysis == nil {
		return nil
	}
	p := d.ModelPreset
	return &p
}

// RecordingExtras — выжимка и счётчики задач для карточки в списке.
type RecordingExtras struct {
	SummaryPreview *string
	Suggested      int
	Accepted       int
}

func (r *Recording) transcribing(version int) bool {
	return version == r.Version && (r.Status == StatusQueued || r.Status == StatusTranscribing)
}

// TranscriptionProgress — конвейер взял запись в работу или продвинулся. Прогресс не убывает:
// события прогресса могут прийти не по порядку.
func (r *Recording) TranscriptionProgress(version int, progress float64) error {
	if !r.transcribing(version) {
		return ErrStale
	}
	p := float32(math.Min(math.Max(progress, 0), 1))
	if math.IsNaN(progress) {
		p = 0
	}
	if r.Progress != nil && *r.Progress > p {
		p = *r.Progress
	}
	r.Status, r.Progress = StatusTranscribing, &p
	return nil
}

// CompleteTranscription принимает результат распознавания: дальше разбор. Без речи — ошибка no_speech, но копия
// для плеера сохраняется: запись можно прослушать.
func (r *Recording) CompleteTranscription(version int, t Transcription) error {
	if !r.transcribing(version) {
		return ErrStale
	}
	d := float32(t.DurationSeconds)
	key, size := t.PlaybackKey, t.PlaybackBytes
	r.DurationSeconds, r.PlaybackKey, r.PlaybackBytes, r.Peaks = &d, &key, &size, t.Peaks
	if TranscriptText(t.Segments) == "" {
		r.fail(ErrorNoSpeech)
		return nil
	}
	r.Status, r.Progress = StatusAnalyzing, nil
	r.ErrorCode, r.ErrorMessage = nil, nil
	return nil
}

// FailTranscription — конвейер не смог распознать запись. Неизвестный код становится internal.
func (r *Recording) FailTranscription(version int, code string) error {
	if !r.transcribing(version) {
		return ErrStale
	}
	r.fail(code)
	return nil
}

// Stall — обработка давно не подаёт признаков жизни (обработчик упал, сообщение потеряно). Зависшее
// распознавание даёт ошибку internal, зависший разбор — analysis_failed (расшифровка цела). version растёт:
// опоздавший результат будет отброшен.
func (r *Recording) Stall() error {
	switch r.Status {
	case StatusTranscribing:
		r.fail(ErrorInternal)
	case StatusAnalyzing:
		r.fail(ErrorAnalysisFailed)
	default:
		return ErrInvalidState
	}
	r.Version++
	return nil
}

func (r *Recording) fail(code string) {
	msg, ok := processingMessages[code]
	if !ok {
		code, msg = ErrorInternal, processingMessages[ErrorInternal]
	}
	r.Status, r.Progress = StatusError, nil
	r.ErrorCode, r.ErrorMessage = &code, &msg
}
