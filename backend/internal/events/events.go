// Package events — внутренний контракт событий между Go-сервисами через RabbitMQ.
//
// Сообщения — JSON. Только идентификаторы, версии и ключи S3: ни расшифровок, ни разборов, ни имён файлов.
// Изменения только добавляющие (новые необязательные поля); потребитель игнорирует неизвестные поля.
// Каждое сообщение несёт message_id = id строки outbox: потребитель по нему отсекает повторную доставку (inbox).
package events

import (
	"time"

	"github.com/google/uuid"
)

// Топики (routing key в обменнике Exchange и имя очереди совпадают).
const (
	// STTRequested — запись загружена или поставлена на повтор: распознать речь. Публикует api, читает pipeline.
	STTRequested = "stt.requested"
)

// Exchange — обменник событий «Тихо» (direct, durable).
const Exchange = "tiho.events"

// DeadLetterExchange — сюда уходят сообщения, которые потребитель отверг окончательно.
const DeadLetterExchange = "tiho.dlx"

// Queues — очереди, которые объявляет каждый сервис при старте (идемпотентно, с одинаковыми аргументами).
// Объявляет и производитель: иначе сообщение, опубликованное до первого запуска потребителя, потеряется.
var Queues = []string{STTRequested}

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
