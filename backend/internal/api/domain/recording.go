package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Ошибки записей и загрузок.
var (
	ErrInvalidState     = errors.New("action is not available in the current recording state")
	ErrNotInTrash       = errors.New("recording is not in trash")
	ErrFileTooLarge     = errors.New("file is larger than the server limit")
	ErrAudioTooLong     = errors.New("audio is longer than the server limit")
	ErrUnsupportedMedia = errors.New("only audio files are accepted")
	ErrUploadClosed     = errors.New("upload is aborted, expired or already completed")
	ErrUploadIncomplete = errors.New("not all parts are uploaded or the size does not match")
)

// RecordingStatus — этап обработки записи.
type RecordingStatus string

// Статусы записи из контракта.
const (
	StatusQueued       RecordingStatus = "queued"
	StatusTranscribing RecordingStatus = "transcribing"
	StatusAnalyzing    RecordingStatus = "analyzing"
	StatusReady        RecordingStatus = "ready"
	StatusError        RecordingStatus = "error"
	StatusCanceled     RecordingStatus = "canceled"
)

// ParseRecordingStatus проверяет фильтр статуса.
func ParseRecordingStatus(s string) (RecordingStatus, error) {
	switch st := RecordingStatus(s); st {
	case StatusQueued, StatusTranscribing, StatusAnalyzing, StatusReady, StatusError, StatusCanceled:
		return st, nil
	}
	return "", invalid("status", "unknown recording status")
}

// Active — запись ещё обрабатывается.
func (s RecordingStatus) Active() bool {
	return s == StatusQueued || s == StatusTranscribing || s == StatusAnalyzing
}

// Source — откуда пришла запись.
type Source string

// Источники записи из контракта.
const (
	SourceAppRecording Source = "app_recording"
	SourceImport       Source = "import"
	SourceShare        Source = "share"
)

// Recording — аудиозапись пользователя и состояние её обработки.
type Recording struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	Status          RecordingStatus
	Version         int
	Title           string
	TitleManual     bool
	Category        string
	CategoryManual  bool
	Favorite        bool
	Source          Source
	Filename        string
	ContentType     string
	Bytes           int64
	DurationSeconds *float32
	RecordedAt      *time.Time
	ModelPreset     string
	S3Key           string
	Progress        *float32 // доля распознанного аудио, пока идёт распознавание
	PlaybackKey     *string  // копия для плеера (AAC в M4A), когда pipeline её сделал
	PlaybackBytes   *int64
	Peaks           []float32 // до 80 значений громкости для волны
	ErrorCode       *string
	ErrorMessage    *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeletedAt       *time.Time
}

// InTrash — запись в корзине.
func (r *Recording) InTrash() bool { return r.DeletedAt != nil }

// Cancel останавливает обработку. version растёт: результат уже идущей обработки будет отброшен.
func (r *Recording) Cancel() error {
	if !r.Status.Active() {
		return ErrInvalidState
	}
	r.Status = StatusCanceled
	r.Version++
	r.Progress = nil
	return nil
}

// Retry ставит запись в очередь заново после ошибки или отмены. С готовой расшифровкой (hasTranscript)
// повторяется только разбор.
func (r *Recording) Retry(hasTranscript bool) error {
	if r.InTrash() || (r.Status != StatusError && r.Status != StatusCanceled) {
		return ErrInvalidState
	}
	if hasTranscript {
		r.startAnalysis()
		return nil
	}
	r.Status = StatusQueued
	r.Version++
	r.Progress = nil
	r.ErrorCode, r.ErrorMessage = nil, nil
	return nil
}

// Trash кладёт запись в корзину и отменяет активную обработку.
func (r *Recording) Trash(now time.Time) error {
	if r.InTrash() {
		return ErrInvalidState
	}
	if r.Status.Active() {
		_ = r.Cancel()
	}
	r.DeletedAt = &now
	return nil
}

// Restore достаёт запись из корзины. Отменённая обработка сама не возобновляется: для неё есть Retry.
func (r *Recording) Restore() error {
	if !r.InTrash() {
		return ErrInvalidState
	}
	r.DeletedAt = nil
	return nil
}

// CheckPurge разрешает окончательное удаление только из корзины.
func (r *Recording) CheckPurge() error {
	if !r.InTrash() {
		return ErrNotInTrash
	}
	return nil
}

// RecordingPatch — ручные правки пользователя; nil — не менять.
type RecordingPatch struct {
	Title    *string
	Category *string
	Favorite *bool
}

// Apply проверяет и применяет правки. Ручные title и category разбор больше не перезаписывает.
func (r *Recording) Apply(p RecordingPatch) error {
	if p.Title == nil && p.Category == nil && p.Favorite == nil {
		return invalid("body", "at least one field is required")
	}
	if p.Title != nil {
		t := strings.TrimSpace(*p.Title)
		if n := utf8.RuneCountInString(t); n < 1 || n > 180 {
			return invalid("title", "must be 1 to 180 characters")
		}
		r.Title, r.TitleManual = t, true
	}
	if p.Category != nil {
		if !slices.Contains(Categories, *p.Category) {
			return invalid("category", "unknown category")
		}
		r.Category, r.CategoryManual = *p.Category, true
	}
	if p.Favorite != nil {
		r.Favorite = *p.Favorite
	}
	return nil
}

// TitleFromFilename — начальное название записи: имя файла без расширения.
func TitleFromFilename(filename string) string {
	t := strings.TrimSpace(filename)
	if i := strings.LastIndexByte(t, '.'); i > 0 {
		t = t[:i]
	}
	t = strings.TrimSpace(t)
	if utf8.RuneCountInString(t) > 180 {
		t = string([]rune(t)[:180])
	}
	if !strings.ContainsFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return "Запись"
	}
	return t
}
