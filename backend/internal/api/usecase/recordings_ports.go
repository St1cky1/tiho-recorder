package usecase

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// RecordingFilter — фильтры и страница архива.
type RecordingFilter struct {
	UserID       uuid.UUID
	Trash        bool
	UpdatedSince *time.Time
	Category     *string
	Favorite     *bool
	Status       *domain.RecordingStatus
	Query        *string
	After        *RecordingCursor
	Limit        int
}

// RecordingCursor — позиция в ленте: (created_at, id) последнего элемента страницы. Тот же вид у задач и идей.
type RecordingCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// TaskFilter — фильтры и страница задач.
type TaskFilter struct {
	UserID      uuid.UUID
	Status      *domain.TaskStatus
	RecordingID *uuid.UUID
	DueFrom     *time.Time
	DueTo       *time.Time
	After       *RecordingCursor
	Limit       int
}

// IdeaFilter — страница идей.
type IdeaFilter struct {
	UserID uuid.UUID
	After  *RecordingCursor
	Limit  int
}

// QueueInspector — сведения об очередях брокера (реализует platform/rabbitmq).
type QueueInspector interface {
	// Consumers — число обработчиков очереди; 0, если очереди нет.
	Consumers(ctx context.Context, queue string) (int, error)
}

// RecordingStore — хранилище записей, загрузок и outbox (реализует adapter/postgres).
type RecordingStore interface {
	InTx(ctx context.Context, fn func(RecordingStore) error) error

	UserDefaultPreset(ctx context.Context, userID uuid.UUID) (string, error)

	// CreateUpload возвращает false, если загрузка с таким Idempotency-Key уже есть.
	CreateUpload(ctx context.Context, u domain.Upload) (domain.Upload, bool, error)
	UploadByKey(ctx context.Context, userID, key uuid.UUID) (domain.Upload, bool, error)
	GetUpload(ctx context.Context, userID, id uuid.UUID) (domain.Upload, bool, error)
	GetUploadForUpdate(ctx context.Context, userID, id uuid.UUID) (domain.Upload, bool, error)
	CloseUpload(ctx context.Context, id uuid.UUID, status domain.UploadStatus, recordingID uuid.UUID, duplicate bool, at time.Time) error
	LockExpiredUploads(ctx context.Context, now time.Time, limit int) ([]domain.Upload, error)
	DeleteClosedUploads(ctx context.Context, before time.Time) (int64, error)

	CreateRecording(ctx context.Context, r domain.Recording, sha256 []byte) (domain.Recording, error)
	FindRecordingBySHA256(ctx context.Context, userID uuid.UUID, sum []byte) (domain.Recording, error)
	GetRecording(ctx context.Context, userID, id uuid.UUID) (domain.Recording, error)
	GetRecordingForUpdate(ctx context.Context, userID, id uuid.UUID) (domain.Recording, error)
	ListRecordings(ctx context.Context, f RecordingFilter) ([]domain.Recording, error)
	SaveRecording(ctx context.Context, r domain.Recording) (domain.Recording, error)
	// DeleteRecording удаляет запись, её загрузки и все производные данные (каскадом).
	DeleteRecording(ctx context.Context, userID, id uuid.UUID) error

	// EnqueueEvent пишет событие в outbox в текущей транзакции.
	EnqueueEvent(ctx context.Context, topic string, payload any) error

	// LockStalledRecordings блокирует записи в status (transcribing или analyzing), не менявшиеся с before.
	LockStalledRecordings(ctx context.Context, status domain.RecordingStatus, before time.Time, limit int) ([]domain.Recording, error)
	// RecordingExtras — выжимки и счётчики задач для карточек; записей без разбора в ответе нет.
	RecordingExtras(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]domain.RecordingExtras, error)
	UserTimezone(ctx context.Context, userID uuid.UUID) (string, error)

	SaveTranscript(ctx context.Context, t domain.Transcript) error
	// GetTranscript возвращает domain.ErrNotFound, если расшифровки нет.
	GetTranscript(ctx context.Context, recordingID uuid.UUID) (domain.Transcript, error)

	// SaveAnalysis заменяет разбор записи и его идеи.
	SaveAnalysis(ctx context.Context, userID uuid.UUID, a domain.Analysis) error
	// GetAnalysis возвращает domain.ErrNotFound, если разбора нет.
	GetAnalysis(ctx context.Context, recordingID uuid.UUID) (domain.Analysis, error)
	// RecordingTasks — задачи записи, новые сверху; forUpdate блокирует их до конца транзакции.
	RecordingTasks(ctx context.Context, recordingID uuid.UUID, forUpdate bool) ([]domain.Task, error)
	DeleteTasks(ctx context.Context, ids []uuid.UUID) error
	InsertTasks(ctx context.Context, tasks []domain.Task) error
	ListTasks(ctx context.Context, f TaskFilter) ([]domain.Task, error)
	// GetTaskForUpdate возвращает domain.ErrNotFound для чужой задачи и задачи записи из корзины.
	GetTaskForUpdate(ctx context.Context, userID, id uuid.UUID) (domain.Task, error)
	SaveTask(ctx context.Context, t domain.Task) (domain.Task, error)
	ListIdeas(ctx context.Context, f IdeaFilter) ([]domain.Idea, error)

	// MarkProcessed отмечает событие в inbox; false — оно уже было обработано.
	MarkProcessed(ctx context.Context, messageID, topic string) (bool, error)
	DeleteProcessed(ctx context.Context, before time.Time) (int64, error)
}

// UploadedPart — часть, которую S3 уже принял.
type UploadedPart struct {
	Number int
	Size   int64
	ETag   string
}

// ErrNoSuchUpload — S3 не знает такую multipart-загрузку (уже собрана или отменена).
var ErrNoSuchUpload = errors.New("no such multipart upload")

// ObjectStore — хранилище файлов (S3). Реализует adapter/s3.
type ObjectStore interface {
	CreateMultipart(ctx context.Context, key, contentType string) (uploadID string, err error)
	PresignPart(ctx context.Context, key, uploadID string, part int, ttl time.Duration) (string, error)
	// ListParts возвращает ErrNoSuchUpload, если загрузки уже нет.
	ListParts(ctx context.Context, key, uploadID string) ([]UploadedPart, error)
	CompleteMultipart(ctx context.Context, key, uploadID string, parts []UploadedPart) error
	AbortMultipart(ctx context.Context, key, uploadID string) error
	// ObjectSize возвращает domain.ErrNotFound, если объекта нет.
	ObjectSize(ctx context.Context, key string) (int64, error)
	// Read читает объект целиком, не больше maxBytes; domain.ErrNotFound, если объекта нет.
	Read(ctx context.Context, key string, maxBytes int64) ([]byte, error)
	// OpenRange открывает length байт объекта начиная с offset; domain.ErrNotFound, если объекта нет.
	OpenRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error)
	// PresignGet — ссылка на скачивание; filename уходит в Content-Disposition ответа S3.
	PresignGet(ctx context.Context, key, filename string, ttl time.Duration) (string, error)
	DeletePrefix(ctx context.Context, prefix string) error
	// DeleteObject удаляет один объект; отсутствующий объект — не ошибка.
	DeleteObject(ctx context.Context, key string) error
}

// OutboxMessage — событие, ожидающее публикации.
type OutboxMessage struct {
	ID      int64
	Topic   string
	Payload []byte
}

// OutboxStore — очередь неопубликованных событий.
type OutboxStore interface {
	InTx(ctx context.Context, fn func(OutboxStore) error) error
	// LockUnpublished блокирует до limit событий (SKIP LOCKED: копии api делят работу).
	LockUnpublished(ctx context.Context, limit int) ([]OutboxMessage, error)
	MarkPublished(ctx context.Context, ids []int64, at time.Time) error
	MarkFailed(ctx context.Context, id int64, reason string) error
	DeletePublished(ctx context.Context, before time.Time) (int64, error)
}

// Publisher — брокер сообщений (RabbitMQ). Publish возвращается после подтверждения брокером.
type Publisher interface {
	Publish(ctx context.Context, topic, messageID string, body []byte) error
}
