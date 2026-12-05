package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/domain"
)

// maxTranscriptRead — предел расшифровки, которую читает разбор (как у api).
const maxTranscriptRead = 8 << 20

// truncatedNote — пометка в «Неясно», если расшифровка не поместилась в промпт.
const truncatedNote = "Запись длинная: разобрана только первая часть расшифровки."

// AnalyzerConfig — настройки разбора.
type AnalyzerConfig struct {
	// Presets — модели пресета по порядку: следующая пробуется, если предыдущая недоступна или ответила
	// не по схеме.
	Presets map[string][]Model
	// MaxInputChars — сколько символов расшифровки уходит в промпт (остальное обрезается).
	MaxInputChars int
	// CallTimeout — предел одного ответа модели.
	CallTimeout time.Duration
}

// Analyzer обрабатывает analysis.requested.<preset>: расшифровка из S3 → модели пресета по цепочке →
// проверка ответа → разбор в S3 → analysis.completed. Сроки переводятся в моменты здесь, по поясу пользователя.
type Analyzer struct {
	objects Objects
	chat    Chat
	pub     Publisher
	cfg     AnalyzerConfig
	log     *slog.Logger
	now     func() time.Time
}

// NewAnalyzer создаёт сценарий. now == nil — системные часы.
func NewAnalyzer(objects Objects, chat Chat, pub Publisher, cfg AnalyzerConfig, log *slog.Logger, now func() time.Time) *Analyzer {
	if now == nil {
		now = time.Now
	}
	if cfg.MaxInputChars <= 0 {
		cfg.MaxInputChars = 48000
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = 15 * time.Minute
	}
	return &Analyzer{objects: objects, chat: chat, pub: pub, cfg: cfg, log: log, now: now}
}

// Handle обрабатывает один запрос. final — последняя попытка: недоступность моделей тогда становится
// окончательной ошибкой (analysis.failed), чтобы запись не зависла в analyzing. Возвращённая ошибка — «повторить».
func (a *Analyzer) Handle(ctx context.Context, req events.AnalysisRequest, final bool) error {
	models, ok := a.cfg.Presets[req.ModelPreset]
	if req.RecordingID == uuid.Nil || req.UserID == uuid.Nil || req.Version < 1 || !ok || len(models) == 0 ||
		!strings.HasPrefix(req.TranscriptKey, events.RecordingPrefix(req.UserID, req.RecordingID)) {
		return ErrBadRequest
	}
	log := a.log.With(slog.String("recording_id", req.RecordingID.String()), slog.Int("version", req.Version),
		slog.String("preset", req.ModelPreset))
	started := a.now()

	data, err := a.objects.Read(ctx, req.TranscriptKey, maxTranscriptRead)
	if errors.Is(err, ErrObjectNotFound) {
		log.Info("recording is gone, request dropped")
		return nil
	}
	if err != nil {
		return fmt.Errorf("read transcript: %w", err)
	}
	var tr events.TranscriptArtifact
	if err := json.Unmarshal(data, &tr); err != nil || len(tr.Segments) == 0 {
		log.Warn("transcript is unusable")
		return a.fail(ctx, req, events.CodeInternal)
	}
	loc, err := time.LoadLocation(req.Timezone)
	if err != nil {
		log.Warn("unknown timezone, due dates in UTC", slog.String("timezone", req.Timezone))
		loc = time.UTC
	}
	system, user, truncated := domain.Prompt(tr.Segments, req.RecordedAt, loc, a.cfg.MaxInputChars)
	schema := domain.ResultSchema(req.Categories)

	out, model, unavailable, err := a.ask(ctx, log, models, system, user, schema, req.Categories)
	switch {
	case ctx.Err() != nil:
		return ctx.Err() // остановка сервиса: сообщение вернётся в очередь
	case err != nil && unavailable && !final:
		log.Warn("no model answered, will retry", slog.String("error", err.Error()))
		return err
	case err != nil:
		code := events.CodeAnalysisFailed
		log.Warn("analysis failed", slog.String("code", code), slog.Bool("final", final))
		return a.fail(ctx, req, code)
	}

	art := domain.Artifact(out, tr.Segments, req.RecordedAt, loc, model.Name, req.ModelPreset)
	if truncated {
		art.Uncertainties = append(art.Uncertainties, truncatedNote)
	}
	body, err := json.Marshal(art)
	if err != nil {
		return err
	}
	key := events.DerivedPrefix(req.UserID, req.RecordingID, req.Version) + "analysis.json"
	if err := a.objects.Put(ctx, key, body, "application/json"); err != nil {
		return fmt.Errorf("upload analysis: %w", err)
	}
	if err := a.publish(ctx, events.AnalysisCompleted, req, events.AnalysisResult{
		RecordingID: req.RecordingID, UserID: req.UserID, Version: req.Version, AnalysisKey: key, CompletedAt: a.now().UTC(),
	}); err != nil {
		return err
	}
	log.Info("analysis completed", slog.String("model", model.Name), slog.Int("tasks", len(art.Tasks)),
		slog.Bool("truncated", truncated), slog.Float64("took_s", a.now().Sub(started).Seconds()))
	return nil
}

// ask опрашивает модели пресета по порядку до первого годного ответа. unavailable — хотя бы одна модель
// была недоступна (тогда есть смысл повторить позже); если все ответили не по схеме — повтор не поможет.
func (a *Analyzer) ask(ctx context.Context, log *slog.Logger, models []Model, system, user string, schema json.RawMessage, categories []string) (domain.LLMOutput, Model, bool, error) {
	var (
		unavailable bool
		lastErr     error
	)
	for _, m := range models {
		callCtx, cancel := context.WithTimeout(ctx, a.cfg.CallTimeout)
		started := a.now()
		raw, err := a.chat.Complete(callCtx, m, system, user, schema)
		cancel()
		if ctx.Err() != nil {
			return domain.LLMOutput{}, m, false, ctx.Err()
		}
		var out domain.LLMOutput
		if err == nil {
			out, err = domain.ParseOutput(raw, categories)
		}
		if err == nil {
			return out, m, false, nil
		}
		if errors.Is(err, ErrModelUnavailable) || errors.Is(err, context.DeadlineExceeded) {
			unavailable = true
		}
		// В лог — только модель, длительность и класс ошибки: ни промпта, ни ответа.
		log.Warn("model failed, trying next", slog.String("model", m.Name), slog.String("error", err.Error()),
			slog.Float64("took_s", a.now().Sub(started).Seconds()))
		lastErr = err
	}
	return domain.LLMOutput{}, Model{}, unavailable, fmt.Errorf("all models failed: %w", lastErr)
}

func (a *Analyzer) fail(ctx context.Context, req events.AnalysisRequest, code string) error {
	return a.publish(ctx, events.AnalysisFailed, req, events.AnalysisFailure{
		RecordingID: req.RecordingID, UserID: req.UserID, Version: req.Version, Code: code, FailedAt: a.now().UTC(),
	})
}

func (a *Analyzer) publish(ctx context.Context, topic string, req events.AnalysisRequest, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := a.pub.Publish(ctx, topic, events.ResultMessageID(topic, req.RecordingID, req.Version), body); err != nil {
		return fmt.Errorf("publish %s: %w", topic, err)
	}
	return nil
}
