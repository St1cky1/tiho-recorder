// Package stt — клиент сервиса распознавания ml/stt по gRPC (контракт proto/stt/v1, код в sttv1).
package stt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/stt/sttv1"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
)

// chunkSize — размер сообщения с аудио (контракт: не больше 1 МиБ).
const chunkSize = 64 << 10

// Client реализует usecase.Recognizer.
type Client struct {
	conn     *grpc.ClientConn
	api      sttv1.SpeechToTextServiceClient
	language string
}

var _ usecase.Recognizer = (*Client)(nil)

// New создаёт клиента. Сервис во внутренней сети, без TLS; соединение поднимается при первом вызове.
func New(addr, language string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, api: sttv1.NewSpeechToTextServiceClient(conn), language: language}, nil
}

// Close закрывает соединение.
func (c *Client) Close() error { return c.conn.Close() }

// Transcribe отправляет PCM частями и собирает сегменты. Ответы сервера читаются параллельно с отправкой.
func (c *Client) Transcribe(ctx context.Context, pcmPath, jobID string, progress func(float64)) (usecase.Transcript, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := c.api.Transcribe(ctx)
	if err != nil {
		return usecase.Transcript{}, mapError(err)
	}

	sendErr := make(chan error, 1)
	go func() { sendErr <- c.send(stream, pcmPath, jobID) }()

	var out usecase.Transcript
	done := false
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Ошибка отправки (файл не читается) важнее, чем отмена потока, которую она вызвала.
			select {
			case serr := <-sendErr:
				if serr != nil {
					return usecase.Transcript{}, serr
				}
			default:
			}
			return usecase.Transcript{}, mapError(err)
		}
		switch ev := msg.GetEvent().(type) {
		case *sttv1.TranscribeResponse_Progress:
			progress(float64(ev.Progress.GetFraction()))
		case *sttv1.TranscribeResponse_Segment:
			s := ev.Segment
			out.Segments = append(out.Segments, events.Segment{Start: s.GetStartSeconds(), End: s.GetEndSeconds(), Text: s.GetText()})
		case *sttv1.TranscribeResponse_Done:
			out.Language, out.Model, done = ev.Done.GetLanguage(), ev.Done.GetModel(), true
		}
	}
	if err := <-sendErr; err != nil {
		return usecase.Transcript{}, err
	}
	if !done {
		return usecase.Transcript{}, errors.New("stt: stream ended without done")
	}
	progress(1)
	return out, nil
}

func (c *Client) send(stream grpc.BidiStreamingClient[sttv1.TranscribeRequest, sttv1.TranscribeResponse], pcmPath, jobID string) error {
	f, err := os.Open(pcmPath) //nolint:gosec // путь во временной папке задачи
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := stream.Send(&sttv1.TranscribeRequest{Payload: &sttv1.TranscribeRequest_Config{Config: &sttv1.TranscribeConfig{
		Encoding:     sttv1.AudioEncoding_AUDIO_ENCODING_PCM_S16LE,
		SampleRateHz: domain.SampleRate,
		Language:     c.language,
		JobId:        jobID,
	}}}); err != nil {
		return sendError(err)
	}
	buf := make([]byte, chunkSize)
	for {
		n, err := io.ReadFull(f, buf)
		if n > 0 {
			if serr := stream.Send(&sttv1.TranscribeRequest{Payload: &sttv1.TranscribeRequest_Audio{Audio: buf[:n]}}); serr != nil {
				return sendError(serr)
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read pcm: %w", err)
		}
	}
	return sendError(stream.CloseSend())
}

// sendError: io.EOF при отправке значит, что сервер закрыл поток; настоящую причину вернёт Recv.
func sendError(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// mapError переводит статусы gRPC в ошибки домена: окончательные отказы сервиса и всё остальное (повторяемо).
// Сообщение статуса в ошибку не попадает: сервер не должен класть туда данные, но проверять нечем.
func mapError(err error) error {
	switch status.Code(err) {
	case codes.InvalidArgument:
		return fmt.Errorf("%w: stt rejected audio", domain.ErrAudioUnreadable)
	case codes.ResourceExhausted:
		return fmt.Errorf("%w: stt limit", domain.ErrAudioTooLong)
	}
	return fmt.Errorf("stt: %s", status.Code(err)) // в том числе DeadlineExceeded по сроку задачи — повторяемо
}
