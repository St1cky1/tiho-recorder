// Package usecase — сценарии конвейера обработки. Здесь же порты: интерфейсы, которые реализуют
// адаптеры (s3, ffmpeg, stt, rabbitmq).
package usecase

import (
	"context"
	"errors"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// ErrObjectNotFound — объекта в S3 нет.
var ErrObjectNotFound = errors.New("object not found")

// Objects — файлы записей в S3.
type Objects interface {
	// Download сохраняет объект в файл path; ErrObjectNotFound, если объекта нет.
	Download(ctx context.Context, key, path string) error
	// Upload кладёт файл path в S3 и возвращает его размер.
	Upload(ctx context.Context, key, path, contentType string) (int64, error)
	Put(ctx context.Context, key string, data []byte, contentType string) error
}

// PreparedAudio — исходник, подготовленный ffmpeg.
type PreparedAudio struct {
	PCMPath      string // 16 кГц, моно, s16le — для распознавания и волны
	Samples      int64
	PlaybackPath string // AAC в M4A — для плеера
}

// DurationSeconds — точная длительность по декодированному аудио.
func (a PreparedAudio) DurationSeconds(sampleRate int) float64 {
	return float64(a.Samples) / float64(sampleRate)
}

// Audio готовит аудио: декодирует, проверяет длительность, делает копию для плеера.
type Audio interface {
	// Prepare пишет файлы в dir. domain.ErrAudioUnreadable — файл не декодируется или в нём нет звука;
	// domain.ErrAudioTooLong — длиннее maxSeconds.
	Prepare(ctx context.Context, input, dir string, maxSeconds float64) (PreparedAudio, error)
}

// Transcript — результат распознавания.
type Transcript struct {
	Language string
	Model    string
	Segments []events.Segment
}

// Recognizer — сервис распознавания речи (ml/stt по gRPC).
type Recognizer interface {
	// Transcribe распознаёт PCM-файл; progress получает долю обработанного аудио (0..1).
	// domain.ErrAudioUnreadable и domain.ErrAudioTooLong — окончательные отказы сервиса, остальное повторяемо.
	Transcribe(ctx context.Context, pcmPath, jobID string, progress func(float64)) (Transcript, error)
}

// Publisher — брокер сообщений. Publish возвращается после подтверждения брокером.
type Publisher interface {
	Publish(ctx context.Context, topic, messageID string, body []byte) error
}
