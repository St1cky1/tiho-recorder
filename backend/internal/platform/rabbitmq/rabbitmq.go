// Package rabbitmq — общее для Go-сервисов: топология очередей «Тихо», издатель с подтверждениями
// и потребитель с отложенными повторами и DLQ.
package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// retryDelay — events.RetryDelay; тесты укорачивают её в своём vhost (export_test.go).
var retryDelay = events.RetryDelay

// DeadLetterQueue — очередь для окончательно отвергнутых сообщений из queue.
func DeadLetterQueue(queue string) string { return queue + ".dlq" }

// RetryQueue — очередь, где сообщение из queue ждёт events.RetryDelay перед повтором.
func RetryQueue(queue string) string { return queue + ".retry" }

// DeclareTopology объявляет обменники, очереди events.Queues и extra (очереди разбора по пресетам).
// Идемпотентно: каждый сервис вызывает при подключении. Очереди quorum (переживают перезапуск брокера);
// отвергнутое сообщение уходит в <queue>.dlq, отложенное — в <queue>.retry, откуда по истечении
// events.RetryDelay возвращается в <queue>.
func DeclareTopology(ch *amqp.Channel, extra ...string) error {
	for _, ex := range []string{events.Exchange, events.DeadLetterExchange, events.RetryExchange} {
		if err := ch.ExchangeDeclare(ex, amqp.ExchangeDirect, true, false, false, false, nil); err != nil {
			return fmt.Errorf("declare exchange %s: %w", ex, err)
		}
	}
	queues := append(slices.Clone(events.Queues), extra...)
	slices.Sort(queues)
	for _, q := range slices.Compact(queues) {
		dlq := DeadLetterQueue(q)
		if _, err := ch.QueueDeclare(dlq, true, false, false, false, amqp.Table{amqp.QueueTypeArg: amqp.QueueTypeQuorum}); err != nil {
			return fmt.Errorf("declare %s: %w", dlq, err)
		}
		if err := ch.QueueBind(dlq, q, events.DeadLetterExchange, false, nil); err != nil {
			return fmt.Errorf("bind %s: %w", dlq, err)
		}
		retry := RetryQueue(q)
		if _, err := ch.QueueDeclare(retry, true, false, false, false, amqp.Table{
			amqp.QueueTypeArg:           amqp.QueueTypeQuorum,
			amqp.QueueMessageTTLArg:     retryDelay.Milliseconds(),
			"x-dead-letter-exchange":    events.Exchange,
			"x-dead-letter-routing-key": q,
			// Возврат из очереди ожидания не должен терять сообщения: at-least-once требует reject-publish.
			"x-dead-letter-strategy": "at-least-once",
			amqp.QueueOverflowArg:    amqp.QueueOverflowRejectPublish,
		}); err != nil {
			return fmt.Errorf("declare %s: %w", retry, err)
		}
		if err := ch.QueueBind(retry, q, events.RetryExchange, false, nil); err != nil {
			return fmt.Errorf("bind %s: %w", retry, err)
		}
		if _, err := ch.QueueDeclare(q, true, false, false, false, amqp.Table{
			amqp.QueueTypeArg:        amqp.QueueTypeQuorum,
			"x-dead-letter-exchange": events.DeadLetterExchange,
		}); err != nil {
			return fmt.Errorf("declare %s: %w", q, err)
		}
		if err := ch.QueueBind(q, q, events.Exchange, false, nil); err != nil {
			return fmt.Errorf("bind %s: %w", q, err)
		}
	}
	return nil
}

// dial подключается к брокеру. Текст ошибки dial может содержать адрес с паролем: наружу он не уходит.
func dial(url, app string) (*amqp.Connection, error) {
	conn, err := amqp.DialConfig(url, amqp.Config{Heartbeat: 10 * time.Second, Properties: amqp.Table{"connection_name": app}})
	if err != nil {
		return nil, errors.New("rabbitmq: dial failed")
	}
	return conn, nil
}

// Publisher публикует постоянные сообщения и ждёт подтверждения брокера.
// Соединение поднимается лениво и пересоздаётся после обрыва. Безопасен для конкурентного вызова.
type Publisher struct {
	url    string
	app    string
	queues []string

	mu   sync.Mutex
	conn *amqp.Connection
	ch   *amqp.Channel
}

// NewPublisher создаёт издателя; app — имя сервиса (AppId сообщений и имя соединения в RabbitMQ),
// queues — очереди сверх events.Queues, в которые он публикует: их нужно объявить до первой публикации,
// иначе сообщение без очереди пропадёт. Подключение — при первой публикации или Ping.
func NewPublisher(url, app string, queues ...string) *Publisher {
	return &Publisher{url: url, app: app, queues: queues}
}

func (p *Publisher) connect() error {
	if p.ch != nil && !p.ch.IsClosed() {
		return nil
	}
	p.closeLocked()
	conn, err := dial(p.url, p.app)
	if err != nil {
		return err
	}
	ch, err := conn.Channel()
	if err == nil {
		err = DeclareTopology(ch, p.queues...)
	}
	if err == nil {
		err = ch.Confirm(false)
	}
	if err != nil {
		_ = conn.Close()
		return err
	}
	p.conn, p.ch = conn, ch
	return nil
}

func (p *Publisher) closeLocked() {
	if p.conn != nil {
		_ = p.conn.Close()
	}
	p.conn, p.ch = nil, nil
}

// Ping проверяет, что брокер доступен.
func (p *Publisher) Ping(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.connect()
}

// Publish отправляет событие с routing key topic в events.Exchange и ждёт подтверждения.
func (p *Publisher) Publish(ctx context.Context, topic, messageID string, body []byte) error {
	return p.publish(ctx, events.Exchange, topic, messageID, body, nil)
}

// publishRetry откладывает сообщение из queue на events.RetryDelay с номером попытки attempt.
func (p *Publisher) publishRetry(ctx context.Context, queue, messageID string, body []byte, attempt int) error {
	return p.publish(ctx, events.RetryExchange, queue, messageID, body, amqp.Table{events.AttemptHeader: int32(attempt)}) //nolint:gosec // попыток единицы
}

func (p *Publisher) publish(ctx context.Context, exchange, key, messageID string, body []byte, headers amqp.Table) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.connect(); err != nil {
		return err
	}
	conf, err := p.ch.PublishWithDeferredConfirmWithContext(ctx, exchange, key, false, false, amqp.Publishing{
		Headers:      headers,
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    messageID,
		Timestamp:    time.Now().UTC(),
		AppId:        p.app,
		Body:         body,
	})
	if err != nil {
		p.closeLocked()
		return fmt.Errorf("publish: %w", err)
	}
	ok, err := conf.WaitContext(ctx)
	if err != nil {
		p.closeLocked()
		return fmt.Errorf("publish confirm: %w", err)
	}
	if !ok {
		return errors.New("publish: broker nacked the message")
	}
	return nil
}

// Consumers — число потребителей очереди (0, если очереди нет). Отдельный канал: пассивное объявление
// несуществующей очереди закрывает канал, и канал публикации не должен от этого страдать.
func (p *Publisher) Consumers(_ context.Context, queue string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.connect(); err != nil {
		return 0, err
	}
	ch, err := p.conn.Channel()
	if err != nil {
		p.closeLocked()
		return 0, fmt.Errorf("open channel: %w", err)
	}
	defer func() { _ = ch.Close() }()
	q, err := ch.QueueDeclarePassive(queue, true, false, false, false, amqp.Table{amqp.QueueTypeArg: amqp.QueueTypeQuorum})
	var aerr *amqp.Error
	if errors.As(err, &aerr) && aerr.Code == amqp.NotFound {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("inspect queue: %w", err)
	}
	return q.Consumers, nil
}

// Close закрывает соединение.
func (p *Publisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeLocked()
	return nil
}
