// Package usecase — сценарии сервиса api. Здесь же объявлены порты: интерфейсы, которые
// реализуют адаптеры (postgres, rabbitmq, s3).
package usecase

import (
	"context"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

// APIVersion — мажорная версия публичного REST-контракта (префикс /api/v1).
const APIVersion = "1"

// Pinger проверяет, что хранилище отвечает. Реализует пул Postgres.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Limits — ограничения сервера, которые приложение показывает пользователю заранее.
type Limits struct {
	MaxUploadBytes     int64
	MaxDurationSeconds int64
}

// Health — ответ проверки доступности.
type Health struct {
	APIVersion       string
	RegistrationMode domain.RegistrationMode
	Limits           Limits
}

// System отвечает на служебные проверки: доступность и готовность принимать трафик.
type System struct {
	deps             []Pinger
	registrationMode domain.RegistrationMode
	limits           Limits
}

// NewSystem создаёт сценарии служебных проверок. more — другие обязательные зависимости (S3).
// RabbitMQ сюда не входит: благодаря outbox api принимает записи и при недоступном брокере.
func NewSystem(db Pinger, mode domain.RegistrationMode, limits Limits, more ...Pinger) *System {
	return &System{deps: append([]Pinger{db}, more...), registrationMode: mode, limits: limits}
}

// Health не трогает базу: процесс жив и знает свои настройки.
func (s *System) Health() Health {
	return Health{APIVersion: APIVersion, RegistrationMode: s.registrationMode, Limits: s.limits}
}

// Ready проверяет зависимости, без которых сервис не может обслуживать запросы.
func (s *System) Ready(ctx context.Context) error {
	for _, d := range s.deps {
		if err := d.Ping(ctx); err != nil {
			return err
		}
	}
	return nil
}
