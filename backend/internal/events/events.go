// Package events — внутренний контракт событий между Go-сервисами через RabbitMQ.
//
// Сообщения — JSON. Только идентификаторы, версии, ключи S3, коды и числа: ни расшифровок, ни разборов,
// ни имён файлов. Тексты лежат в S3 под префиксом записи (TranscriptArtifact) и удаляются вместе с ней.
// Изменения только добавляющие (новые необязательные поля); потребитель игнорирует неизвестные поля.
// Каждое сообщение несёт message_id: потребитель по нему отсекает повторную доставку (inbox).
package events

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Топики (routing key в обменнике Exchange и имя очереди совпадают).
const (
	// STTRequested — запись загружена или поставлена на повтор: распознать речь. Публикует api, читает pipeline.
	STTRequested = "stt.requested"
	// STTProgress — распознавание идёт. Публикует pipeline, читает api (queued → transcribing, прогресс).
	STTProgress = "stt.progress"
	// STTCompleted — распознавание готово, результат в S3. Публикует pipeline, читает api.
	STTCompleted = "stt.completed"
	// STTFailed — распознать не удалось окончательно. Публикует pipeline, читает api.
	STTFailed = "stt.failed"
	// AnalysisCompleted — разбор готов, результат в S3. Публикует pipeline, читает api.
	AnalysisCompleted = "analysis.completed"
	// AnalysisFailed — разобрать не удалось окончательно. Публикует pipeline, читает api.
	AnalysisFailed = "analysis.failed"
)

// AnalysisQueue — очередь запросов разбора пресетом preset (analysis.requested.<preset>). Публикует api,
// читает pipeline, у которого этот пресет настроен. Своя очередь у пресета: запись ждёт обработчика с нужной
// моделью, а число потребителей очереди показывает, доступен ли пресет (GET /models).
func AnalysisQueue(preset string) string { return "analysis.requested." + preset }

// Exchange — обменник событий «Тихо» (direct, durable).
const Exchange = "tiho.events"

// DeadLetterExchange — сюда уходят сообщения, которые потребитель отверг окончательно.
const DeadLetterExchange = "tiho.dlx"

// RetryExchange — отложенный повтор: сообщение ждёт RetryDelay в <queue>.retry и возвращается в очередь.
const RetryExchange = "tiho.retry"

// RetryDelay — пауза перед повтором. Входит в аргументы очередей <queue>.retry: менять вместе с их пересозданием.
const RetryDelay = 30 * time.Second

// AttemptHeader — номер попытки обработки сообщения (с 1). Отсутствует у первой доставки.
const AttemptHeader = "x-tiho-attempt"

// Queues — очереди, которые объявляет каждый сервис при старте (идемпотентно, с одинаковыми аргументами).
// Объявляет и производитель: иначе сообщение, опубликованное до первого запуска потребителя, потеряется.
// Очереди разбора по пресетам (AnalysisQueue) объявляют те, кто знает пресеты: api и pipeline.
var Queues = []string{STTRequested, STTProgress, STTCompleted, STTFailed, AnalysisCompleted, AnalysisFailed}

// STTRequest — тело события stt.requested.
type STTRequest struct {
	RecordingID uuid.UUID `json:"recording_id"`
	UserID      uuid.UUID `json:"user_id"`
	// Version — версия записи на момент постановки. Результат с меньшей версией api отбросит.
	Version     int       `json:"version"`
	S3Key       string    `json:"s3_key"`
	ContentType string    `json:"content_type"`
	ModelPreset string    `json:"model_preset"`
	RequestedAt time.Time `json:"requested_at"`
}

// STTProgressEvent — тело события stt.progress. Первое приходит, когда pipeline взял запись в работу.
type STTProgressEvent struct {
	RecordingID uuid.UUID `json:"recording_id"`
	UserID      uuid.UUID `json:"user_id"`
	Version     int       `json:"version"`
	// Progress — доля распознанного аудио, от 0 до 1.
	Progress float64   `json:"progress"`
	At       time.Time `json:"at"`
}

// STTResult — тело события stt.completed. Расшифровка — в S3 по TranscriptKey (TranscriptArtifact).
type STTResult struct {
	RecordingID     uuid.UUID `json:"recording_id"`
	UserID          uuid.UUID `json:"user_id"`
	Version         int       `json:"version"`
	TranscriptKey   string    `json:"transcript_key"`
	PlaybackKey     string    `json:"playback_key"` // AAC в M4A для плеера
	PlaybackBytes   int64     `json:"playback_bytes"`
	DurationSeconds float64   `json:"duration_seconds"` // точная, по декодированному аудио
	CompletedAt     time.Time `json:"completed_at"`
}

// Коды окончательных ошибок распознавания (совпадают с ProcessingError.code контракта).
const (
	CodeAudioUnreadable = "audio_unreadable"
	CodeAudioTooLong    = "audio_too_long"
	CodeInternal        = "internal"
	// CodeAnalysisFailed — ни одна модель пресета не дала годного разбора; расшифровка при этом готова.
	CodeAnalysisFailed = "analysis_failed"
)

// STTFailure — тело события stt.failed.
type STTFailure struct {
	RecordingID uuid.UUID `json:"recording_id"`
	UserID      uuid.UUID `json:"user_id"`
	Version     int       `json:"version"`
	Code        string    `json:"code"`
	FailedAt    time.Time `json:"failed_at"`
}

// TranscriptArtifact — расшифровка в S3 (JSON). Пишет pipeline, читает api. Содержит данные пользователя:
// лежит только под префиксом записи и удаляется вместе с ней.
type TranscriptArtifact struct {
	Language        string    `json:"language"`
	Model           string    `json:"model"`
	DurationSeconds float64   `json:"duration_seconds"`
	Segments        []Segment `json:"segments"`
	// Peaks — до 80 значений громкости от 0 до 1 для волны в списке записей.
	Peaks []float32 `json:"peaks"`
}

// Segment — фрагмент расшифровки с границами в секундах.
type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// RecordingPrefix — префикс всех файлов записи в S3. Имени файла пользователя в ключах нет.
func RecordingPrefix(userID, recordingID uuid.UUID) string {
	return fmt.Sprintf("users/%s/recordings/%s/", userID, recordingID)
}

// DerivedPrefix — файлы, которые pipeline сделал для версии записи. Версия в ключе: результат отменённой
// обработки не перезапишет результат новой, а api удалит его, не задев принятый.
func DerivedPrefix(userID, recordingID uuid.UUID, version int) string {
	return fmt.Sprintf("%sderived/v%d/", RecordingPrefix(userID, recordingID), version)
}

// ResultMessageID — message_id итогового события (stt.completed / stt.failed / analysis.*) для версии записи.
// Один на версию: повторная обработка того же запроса даёт тот же id, и api отсечёт дубль.
func ResultMessageID(topic string, recordingID uuid.UUID, version int) string {
	return fmt.Sprintf("%s:%s:v%d", topic, recordingID, version)
}

// AnalysisRequest — тело события analysis.requested.<preset>.
type AnalysisRequest struct {
	RecordingID uuid.UUID `json:"recording_id"`
	UserID      uuid.UUID `json:"user_id"`
	Version     int       `json:"version"`
	ModelPreset string    `json:"model_preset"`
	// TranscriptKey — принятая расшифровка (TranscriptArtifact) в S3.
	TranscriptKey string `json:"transcript_key"`
	// RecordedAt — когда сделана запись (или загружена, если время записи неизвестно): от неё считается
	// «в пятницу». Timezone — IANA-пояс пользователя.
	RecordedAt time.Time `json:"recorded_at"`
	Timezone   string    `json:"timezone"`
	// Categories — из чего выбирать категорию записи.
	Categories  []string  `json:"categories"`
	RequestedAt time.Time `json:"requested_at"`
}

// AnalysisResult — тело события analysis.completed. Разбор — в S3 по AnalysisKey (AnalysisArtifact).
type AnalysisResult struct {
	RecordingID uuid.UUID `json:"recording_id"`
	UserID      uuid.UUID `json:"user_id"`
	Version     int       `json:"version"`
	AnalysisKey string    `json:"analysis_key"`
	CompletedAt time.Time `json:"completed_at"`
}

// AnalysisFailure — тело события analysis.failed. Code — CodeAnalysisFailed или CodeInternal.
type AnalysisFailure struct {
	RecordingID uuid.UUID `json:"recording_id"`
	UserID      uuid.UUID `json:"user_id"`
	Version     int       `json:"version"`
	Code        string    `json:"code"`
	FailedAt    time.Time `json:"failed_at"`
}

// AnalysisArtifact — разбор в S3 (JSON). Пишет pipeline, читает api. Содержит данные пользователя:
// лежит только под префиксом записи и удаляется вместе с ней.
type AnalysisArtifact struct {
	Title         string         `json:"title"`
	Category      string         `json:"category"`
	Summary       string         `json:"summary"`
	KeyPoints     []string       `json:"key_points"`
	Ideas         []string       `json:"ideas"`
	Uncertainties []string       `json:"uncertainties"`
	Tasks         []AnalysisTask `json:"tasks"`
	// Model — фактическая модель (с учётом запасных), ModelPreset — пресет запроса.
	Model       string `json:"model"`
	ModelPreset string `json:"model_preset"`
}

// AnalysisTask — задача из разбора.
type AnalysisTask struct {
	Text     string `json:"text"`
	Evidence string `json:"evidence"`
	DueHint  string `json:"due_hint"`
	// DueAt — срок, если он назван; без названного времени — 09:00 по поясу пользователя и DueHasTime=false.
	DueAt      *time.Time `json:"due_at,omitempty"`
	DueHasTime bool       `json:"due_has_time"`
	// SegmentStart — начало фрагмента расшифровки, где сказано о задаче, в секундах.
	SegmentStart *float64 `json:"segment_start,omitempty"`
}
