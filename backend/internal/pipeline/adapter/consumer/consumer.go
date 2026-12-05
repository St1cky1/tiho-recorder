// Package consumer — входящие запросы конвейера из RabbitMQ: разбор JSON и вызов сценариев usecase.
package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/rabbitmq"
)

// STTRequested — обработчик очереди stt.requested.
func STTRequested(t *usecase.Transcriber) rabbitmq.Handler {
	return func(ctx context.Context, d rabbitmq.Delivery) error {
		var req events.STTRequest
		if err := json.Unmarshal(d.Body, &req); err != nil {
			// Текст ошибки JSON может процитировать тело: в лог идёт только факт.
			return fmt.Errorf("%w: body is not valid JSON", rabbitmq.ErrReject)
		}
		err := t.Handle(ctx, req, d.Final)
		if errors.Is(err, usecase.ErrBadRequest) {
			return fmt.Errorf("%w: %w", rabbitmq.ErrReject, err)
		}
		return err
	}
}

// AnalysisRequested — обработчик очереди analysis.requested.<preset>.
func AnalysisRequested(a *usecase.Analyzer) rabbitmq.Handler {
	return func(ctx context.Context, d rabbitmq.Delivery) error {
		var req events.AnalysisRequest
		if err := json.Unmarshal(d.Body, &req); err != nil {
			return fmt.Errorf("%w: body is not valid JSON", rabbitmq.ErrReject)
		}
		err := a.Handle(ctx, req, d.Final)
		if errors.Is(err, usecase.ErrBadRequest) {
			return fmt.Errorf("%w: %w", rabbitmq.ErrReject, err)
		}
		return err
	}
}
