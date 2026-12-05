package domain

import (
	"encoding/hex"
	"mime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Пределы S3 multipart: часть не меньше 5 МиБ (кроме последней), частей не больше 10 000.
const (
	MinPartSize = 5 << 20
	MaxParts    = 10_000
)

// UploadStatus — состояние загрузки.
type UploadStatus string

// Статусы загрузки из контракта.
const (
	UploadOpen      UploadStatus = "open"
	UploadCompleted UploadStatus = "completed"
	UploadAborted   UploadStatus = "aborted"
)

// Upload — загрузка файла в S3 частями. RecordingID выдаётся заранее: он входит в ключ объекта.
type Upload struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	IdempotencyKey  uuid.UUID
	RecordingID     uuid.UUID
	S3Key           string
	S3UploadID      string
	Filename        string
	ContentType     string
	Bytes           int64
	PartSize        int64
	SHA256          []byte
	DurationSeconds *float32
	RecordedAt      *time.Time
	Source          Source
	ModelPreset     string
	Status          UploadStatus
	Duplicate       bool // файл с тем же sha256 уже был: RecordingID указывает на существующую запись
	CreatedAt       time.Time
	ExpiresAt       time.Time
	ClosedAt        *time.Time
}

// Parts — сколько частей ждём.
func (u *Upload) Parts() int { return int((u.Bytes + u.PartSize - 1) / u.PartSize) }

// PartSizeFor выбирает размер части: 5 МиБ, а для очень больших файлов — больше, чтобы уложиться в 10 000 частей.
func PartSizeFor(bytes int64) int64 {
	return max(MinPartSize, (bytes+MaxParts-1)/MaxParts)
}

// UploadLimits — ограничения сервера из /health.
type UploadLimits struct {
	MaxBytes           int64
	MaxDurationSeconds int64
}

// UploadRequest — сырые поля запроса POST /uploads.
type UploadRequest struct {
	Filename        string
	ContentType     string
	Bytes           int64
	SHA256          *string
	DurationSeconds *float32
	RecordedAt      *time.Time
	Source          *string
	ModelPreset     *string
}

// UploadSpec — проверенные поля новой загрузки.
type UploadSpec struct {
	Filename        string
	ContentType     string
	Bytes           int64
	SHA256          []byte
	DurationSeconds *float32
	RecordedAt      *time.Time
	Source          Source
	ModelPreset     *string // nil — пресет пользователя по умолчанию
}

// ParseUpload проверяет запрос на загрузку.
func ParseUpload(req UploadRequest, limits UploadLimits, presets []string) (UploadSpec, error) {
	name, err := cleanFilename(req.Filename)
	if err != nil {
		return UploadSpec{}, err
	}
	mediaType, _, err := mime.ParseMediaType(req.ContentType)
	if err != nil || !strings.HasPrefix(mediaType, "audio/") {
		return UploadSpec{}, ErrUnsupportedMedia
	}
	if req.Bytes <= 0 {
		return UploadSpec{}, invalid("bytes", "must be positive")
	}
	if req.Bytes > limits.MaxBytes {
		return UploadSpec{}, ErrFileTooLarge
	}
	spec := UploadSpec{Filename: name, ContentType: mediaType, Bytes: req.Bytes, RecordedAt: req.RecordedAt, Source: SourceImport}
	if req.SHA256 != nil {
		sum, err := hex.DecodeString(*req.SHA256)
		if err != nil || len(sum) != 32 || strings.ToLower(*req.SHA256) != *req.SHA256 {
			return UploadSpec{}, invalid("sha256", "must be 64 lowercase hex characters")
		}
		spec.SHA256 = sum
	}
	if d := req.DurationSeconds; d != nil {
		if *d < 0 {
			return UploadSpec{}, invalid("duration_seconds", "must not be negative")
		}
		if int64(*d) > limits.MaxDurationSeconds {
			return UploadSpec{}, ErrAudioTooLong
		}
		spec.DurationSeconds = d
	}
	if req.Source != nil {
		switch s := Source(*req.Source); s {
		case SourceAppRecording, SourceImport, SourceShare:
			spec.Source = s
		default:
			return UploadSpec{}, invalid("source", "must be app_recording, import or share")
		}
	}
	if req.ModelPreset != nil {
		if err := ValidatePreset(*req.ModelPreset, presets); err != nil {
			return UploadSpec{}, invalid("model_preset", "unknown model preset")
		}
		spec.ModelPreset = req.ModelPreset
	}
	return spec, nil
}

// cleanFilename оставляет только базовое имя без управляющих символов (1–255 символов).
func cleanFilename(s string) (string, error) {
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > 255 || s == "." || s == ".." {
		return "", invalid("filename", "must be 1 to 255 characters")
	}
	return s, nil
}
