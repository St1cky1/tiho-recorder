package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
)

// TranscriberConfig — настройки распознавания.
type TranscriberConfig struct {
	MaxDurationSeconds float64
	WorkDir            string        // временные файлы задачи; удаляются после неё
	ProgressEvery      time.Duration // не чаще одного события прогресса за этот срок
}

// Transcriber обрабатывает stt.requested: исходник из S3 → ffmpeg → копия для плеера и волна →
// распознавание → расшифровка в S3 → stt.completed. Базы у pipeline нет: результат и ошибки
// уходят в api событиями, а api решает, принять ли их (по версии записи).
type Transcriber struct {
	objects Objects
	audio   Audio
	stt     Recognizer
	pub     Publisher
	cfg     TranscriberConfig
	log     *slog.Logger
	now     func() time.Time
}

// NewTranscriber создаёт сценарий. now == nil — системные часы.
func NewTranscriber(objects Objects, audio Audio, stt Recognizer, pub Publisher, cfg TranscriberConfig, log *slog.Logger, now func() time.Time) *Transcriber {
	if now == nil {
		now = time.Now
	}
	if cfg.ProgressEvery <= 0 {
		cfg.ProgressEvery = 2 * time.Second
	}
	return &Transcriber{objects: objects, audio: audio, stt: stt, pub: pub, cfg: cfg, log: log, now: now}
}

// ErrBadRequest — сообщение нарушает контракт: повтор не поможет.
var ErrBadRequest = errors.New("malformed pipeline request")

// classify возвращает код ошибки для api и признак того, что ошибка окончательная.
func classify(err error) (code string, permanent bool) {
	switch {
	case errors.Is(err, domain.ErrAudioUnreadable):
		return events.CodeAudioUnreadable, true
	case errors.Is(err, domain.ErrAudioTooLong):
		return events.CodeAudioTooLong, true
	}
	return events.CodeInternal, false
}

// Handle обрабатывает один запрос. final — последняя попытка: тогда и повторяемая ошибка становится
// окончательной (stt.failed с кодом internal), чтобы запись не зависла в transcribing.
// Возвращённая ошибка означает «повторить позже».
func (t *Transcriber) Handle(ctx context.Context, req events.STTRequest, final bool) error {
	if req.RecordingID == uuid.Nil || req.UserID == uuid.Nil || req.Version < 1 || req.S3Key == "" {
		return ErrBadRequest
	}
	log := t.log.With(slog.String("recording_id", req.RecordingID.String()), slog.Int("version", req.Version))
	started := t.now()
	err := t.run(ctx, log, req)
	switch {
	case err == nil:
		log.Info("transcription completed", slog.Float64("took_s", t.now().Sub(started).Seconds()))
		return nil
	case errors.Is(err, domain.ErrRecordingGone):
		log.Info("recording is gone, request dropped")
		return nil
	case ctx.Err() != nil:
		return err
	}
	code, permanent := classify(err)
	if !permanent && !final {
		return err
	}
	log.Warn("transcription failed", slog.String("code", code), slog.String("error", err.Error()))
	body, _ := json.Marshal(events.STTFailure{
		RecordingID: req.RecordingID, UserID: req.UserID, Version: req.Version, Code: code, FailedAt: t.now().UTC(),
	})
	return t.pub.Publish(ctx, events.STTFailed, events.ResultMessageID(events.STTFailed, req.RecordingID, req.Version), body)
}

func (t *Transcriber) run(ctx context.Context, log *slog.Logger, req events.STTRequest) error {
	dir, err := os.MkdirTemp(t.cfg.WorkDir, "tiho-job-*")
	if err != nil {
		return fmt.Errorf("work dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	progress := t.progressPublisher(ctx, log, req)
	progress(0) // api переводит запись в transcribing

	input := filepath.Join(dir, "original")
	if err := t.objects.Download(ctx, req.S3Key, input); errors.Is(err, ErrObjectNotFound) {
		return domain.ErrRecordingGone
	} else if err != nil {
		return fmt.Errorf("download original: %w", err)
	}
	audio, err := t.audio.Prepare(ctx, input, dir, t.cfg.MaxDurationSeconds)
	if err != nil {
		return err
	}
	_ = os.Remove(input) // место на диске нужно под следующие задачи
	duration := audio.DurationSeconds(domain.SampleRate)

	pcm, err := os.Open(audio.PCMPath)
	if err != nil {
		return err
	}
	peaks, err := domain.Peaks(pcm, audio.Samples, domain.PeakCount)
	_ = pcm.Close()
	if err != nil {
		return fmt.Errorf("peaks: %w", err)
	}

	prefix := events.DerivedPrefix(req.UserID, req.RecordingID, req.Version)
	playbackKey := prefix + "playback.m4a"
	playbackBytes, err := t.objects.Upload(ctx, playbackKey, audio.PlaybackPath, "audio/mp4")
	if err != nil {
		return fmt.Errorf("upload playback: %w", err)
	}

	// Распознавание на CPU идёт до реального времени и дольше: срок растёт с длиной записи.
	sttCtx, cancel := context.WithTimeout(ctx, 10*time.Minute+time.Duration(2*duration)*time.Second)
	defer cancel()
	sttStarted := t.now()
	tr, err := t.stt.Transcribe(sttCtx, audio.PCMPath, req.RecordingID.String(), progress)
	if err != nil {
		return fmt.Errorf("transcribe: %w", err)
	}
	log.Info("speech recognized", slog.Float64("audio_s", duration), slog.Float64("stt_s", t.now().Sub(sttStarted).Seconds()),
		slog.Int("segments", len(tr.Segments)), slog.String("model", tr.Model))

	segments := tr.Segments
	if segments == nil {
		segments = []events.Segment{}
	}
	body, err := json.Marshal(events.TranscriptArtifact{
		Language: tr.Language, Model: tr.Model, DurationSeconds: duration, Segments: segments, Peaks: peaks,
	})
	if err != nil {
		return err
	}
	transcriptKey := prefix + "transcript.json"
	if err := t.objects.Put(ctx, transcriptKey, body, "application/json"); err != nil {
		return fmt.Errorf("upload transcript: %w", err)
	}

	result, err := json.Marshal(events.STTResult{
		RecordingID:     req.RecordingID,
		UserID:          req.UserID,
		Version:         req.Version,
		TranscriptKey:   transcriptKey,
		PlaybackKey:     playbackKey,
		PlaybackBytes:   playbackBytes,
		DurationSeconds: duration,
		CompletedAt:     t.now().UTC(),
	})
	if err != nil {
		return err
	}
	return t.pub.Publish(ctx, events.STTCompleted, events.ResultMessageID(events.STTCompleted, req.RecordingID, req.Version), result)
}

// progressPublisher возвращает функцию, которая сообщает прогресс api не чаще cfg.ProgressEvery и только
// при росте хотя бы на процент. Прогресс — подсказка для интерфейса: сбой публикации не прерывает задачу.
func (t *Transcriber) progressPublisher(ctx context.Context, log *slog.Logger, req events.STTRequest) func(float64) {
	var (
		last     time.Time
		lastSent = -1.0
	)
	return func(p float64) {
		now := t.now()
		if lastSent >= 0 && (now.Sub(last) < t.cfg.ProgressEvery || p-lastSent < 0.01) {
			return
		}
		body, _ := json.Marshal(events.STTProgressEvent{
			RecordingID: req.RecordingID, UserID: req.UserID, Version: req.Version, Progress: p, At: now.UTC(),
		})
		id := fmt.Sprintf("%s:%s:v%d:%s", events.STTProgress, req.RecordingID, req.Version, strconv.FormatInt(now.UnixNano(), 36))
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := t.pub.Publish(pctx, events.STTProgress, id, body); err != nil {
			log.Debug("progress publish failed", slog.String("error", err.Error()))
			return
		}
		last, lastSent = now, p
	}
}
