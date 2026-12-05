// Package consumer — входящие события конвейера из RabbitMQ: разбор JSON и вызов сценариев usecase.Processing.
package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/rabbitmq"
)

// Handlers — обработчики очередей, которые читает api.
func Handlers(p *usecase.Processing) map[string]rabbitmq.Handler {
	return map[string]rabbitmq.Handler{
		events.STTProgress: func(ctx context.Context, d rabbitmq.Delivery) error {
			var ev events.STTProgressEvent
			if err := decode(d, &ev); err != nil {
				return err
			}
			return reject(p.STTProgress(ctx, ev))
		},
		events.STTCompleted: func(ctx context.Context, d rabbitmq.Delivery) error {
			var ev events.STTResult
			if err := decode(d, &ev); err != nil {
				return err
			}
			return reject(p.STTCompleted(ctx, d.MessageID, ev))
		},
		events.STTFailed: func(ctx context.Context, d rabbitmq.Delivery) error {
			var ev events.STTFailure
			if err := decode(d, &ev); err != nil {
				return err
			}
			return reject(p.STTFailed(ctx, d.MessageID, ev))
		},
		events.AnalysisCompleted: func(ctx context.Context, d rabbitmq.Delivery) error {
			var ev events.AnalysisResult
			if err := decode(d, &ev); err != nil {
				return err
			}
			return reject(p.AnalysisCompleted(ctx, d.MessageID, ev))
		},
		events.AnalysisFailed: func(ctx context.Context, d rabbitmq.Delivery) error {
			var ev events.AnalysisFailure
			if err := decode(d, &ev); err != nil {
				return err
			}
			return reject(p.AnalysisFailed(ctx, d.MessageID, ev))
		},
	}
}

// decode разбирает тело. Без message_id нельзя отсечь повтор: такое сообщение нарушает контракт.
func decode(d rabbitmq.Delivery, v any) error {
	if d.MessageID == "" {
		return fmt.Errorf("%w: no message_id", rabbitmq.ErrReject)
	}
	if err := json.Unmarshal(d.Body, v); err != nil {
		// Текст ошибки JSON может процитировать тело: в лог идёт только факт.
		return fmt.Errorf("%w: body is not valid JSON", rabbitmq.ErrReject)
	}
	return nil
}

// reject превращает ошибки, которые повтор не исправит, в отказ без повторов (сразу в DLQ).
func reject(err error) error {
	if errors.Is(err, usecase.ErrBadEvent) {
		return fmt.Errorf("%w: %w", rabbitmq.ErrReject, err)
	}
	return err
}
