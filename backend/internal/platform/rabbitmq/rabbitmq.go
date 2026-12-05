// Package rabbitmq — общее для Go-сервисов: топология очередей «Тихо» и издатель с подтверждениями.
package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// DeadLetterQueue — очередь для окончательно отвергнутых сообщений из queue.
func DeadLetterQueue(queue string) string { return queue + ".dlq" }

// DeclareTopology объявляет обменники и очереди. Идемпотентно: каждый сервис вызывает при подключении.
// Очереди quorum (переживают перезапуск брокера); отвергнутое сообщение уходит в <queue>.dlq.
func DeclareTopology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(events.Exchange, amqp.ExchangeDirect, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange: %w", err)
	}
	if err := ch.ExchangeDeclare(events.DeadLetterExchange, amqp.ExchangeDirect, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dead letter exchange: %w", err)
	}
	for _, q := range events.Queues {
		dlq := DeadLetterQueue(q)
		if _, err := ch.QueueDeclare(dlq, true, false, false, false, amqp.Table{amqp.QueueTypeArg: amqp.QueueTypeQuorum}); err != nil {
			return fmt.Errorf("declare %s: %w", dlq, err)
		}
		if err := ch.QueueBind(dlq, q, events.DeadLetterExchange, false, nil); err != nil {
			return fmt.Errorf("bind %s: %w", dlq, err)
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

// Publisher публикует постоянные сообщения в events.Exchange и ждёт подтверждения брокера.
// Соединение поднимается лениво и пересоздаётся после обрыва. Безопасен для конкурентного вызова.
type Publisher struct {
	url string

	mu   sync.Mutex
	conn *amqp.Connection
	ch   *amqp.Channel
}

// NewPublisher создаёт издателя; подключение — при первой публикации или Ping.
func NewPublisher(url string) *Publisher { return &Publisher{url: url} }

func (p *Publisher) connect() error {
	if p.ch != nil && !p.ch.IsClosed() {
		return nil
	}
	p.closeLocked()
	conn, err := amqp.DialConfig(p.url, amqp.Config{Heartbeat: 10 * time.Second, Properties: amqp.Table{"connection_name": "tiho-api"}})
	if err != nil {
		return errors.New("rabbitmq: dial failed") // в ошибке dial может быть адрес с паролем
	}
	ch, err := conn.Channel()
	if err == nil {
		err = DeclareTopology(ch)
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

// Publish отправляет сообщение с routing key topic и ждёт подтверждения.
func (p *Publisher) Publish(ctx context.Context, topic, messageID string, body []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.connect(); err != nil {
		return err
	}
	conf, err := p.ch.PublishWithDeferredConfirmWithContext(ctx, events.Exchange, topic, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    messageID,
		Timestamp:    time.Now().UTC(),
		AppId:        "tiho-api",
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

// Close закрывает соединение.
func (p *Publisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeLocked()
	return nil
}
