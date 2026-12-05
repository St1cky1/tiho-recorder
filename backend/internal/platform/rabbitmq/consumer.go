package rabbitmq

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
)

// ErrReject — сообщение не обработать никогда (не разбирается, нарушает контракт): сразу в DLQ, без повторов.
var ErrReject = errors.New("message rejected")

// Delivery — сообщение для обработчика.
type Delivery struct {
	MessageID string
	Body      []byte
	Attempt   int  // номер попытки, с 1
	Final     bool // последняя попытка: при ошибке сообщение уйдёт в DLQ
}

// Handler обрабатывает сообщение. nil — подтвердить; ErrReject — в DLQ; другая ошибка — повторить через
// events.RetryDelay (после последней попытки — в DLQ). Если контекст отменён (остановка сервиса),
// сообщение возвращается в очередь, попытка не засчитывается.
type Handler func(ctx context.Context, d Delivery) error

// ConsumerConfig — настройки потребителя одной очереди.
type ConsumerConfig struct {
	URL         string
	App         string // имя сервиса для соединения и повторных публикаций
	Queue       string
	Prefetch    int // сообщений в работе одновременно (столько же обработчиков)
	MaxAttempts int // ≥ 1
	Log         *slog.Logger
}

// Consumer читает очередь с подтверждением после обработки и переподключается после обрыва.
type Consumer struct {
	cfg   ConsumerConfig
	retry *Publisher
	ready atomic.Bool
}

// NewConsumer создаёт потребителя. Подключение — в Run.
func NewConsumer(cfg ConsumerConfig) *Consumer {
	cfg.Prefetch = max(cfg.Prefetch, 1)
	cfg.MaxAttempts = max(cfg.MaxAttempts, 1)
	return &Consumer{cfg: cfg, retry: NewPublisher(cfg.URL, cfg.App+"-retry", cfg.Queue)}
}

// Ready — потребитель подключён и получает сообщения.
func (c *Consumer) Ready() bool { return c.ready.Load() }

// Run читает очередь до отмены ctx. Обрыв соединения не ошибка: Run переподключается с паузой до 30 с.
func (c *Consumer) Run(ctx context.Context, h Handler) {
	defer func() { _ = c.retry.Close() }()
	wait := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := c.session(ctx, h)
		c.ready.Store(false)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			wait = time.Second // соединение жило долго: это новый сбой, а не продолжение старого
		}
		c.cfg.Log.Warn("consumer disconnected", slog.String("queue", c.cfg.Queue), slog.String("error", errText(err)), slog.String("retry_in", wait.String()))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 30*time.Second)
	}
}

func errText(err error) string {
	if err == nil {
		return "connection closed"
	}
	return err.Error()
}

// session — одно соединение: объявить топологию, читать очередь, пока соединение живо и ctx не отменён.
func (c *Consumer) session(ctx context.Context, h Handler) error {
	conn, err := dial(c.cfg.URL, c.cfg.App)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if err := DeclareTopology(ch, c.cfg.Queue); err != nil {
		return err
	}
	if err := ch.Qos(c.cfg.Prefetch, 0, false); err != nil {
		return err
	}
	tag := c.cfg.App + "-" + c.cfg.Queue
	deliveries, err := ch.Consume(c.cfg.Queue, tag, false, false, false, false, nil)
	if err != nil {
		return err
	}
	c.ready.Store(true)
	c.cfg.Log.Info("consuming", slog.String("queue", c.cfg.Queue), slog.Int("prefetch", c.cfg.Prefetch))

	// Остановка: перестаём получать новые сообщения; начатые обработчики видят отменённый ctx
	// и возвращают сообщения в очередь, после чего канал deliveries закрывается.
	stop := context.AfterFunc(ctx, func() { _ = ch.Cancel(tag, false) })
	defer stop()

	var wg sync.WaitGroup
	for range c.cfg.Prefetch {
		wg.Go(func() {
			for d := range deliveries {
				c.handle(ctx, h, d)
			}
		})
	}
	wg.Wait()
	return nil
}

func attemptOf(d amqp.Delivery) int {
	switch v := d.Headers[events.AttemptHeader].(type) {
	case int32:
		return max(int(v), 1)
	case int64:
		return max(int(v), 1)
	case int:
		return max(v, 1)
	}
	return 1
}

func (c *Consumer) handle(ctx context.Context, h Handler, d amqp.Delivery) {
	attempt := attemptOf(d)
	final := attempt >= c.cfg.MaxAttempts
	err := h(ctx, Delivery{MessageID: d.MessageId, Body: d.Body, Attempt: attempt, Final: final})
	log := c.cfg.Log.With(slog.String("queue", c.cfg.Queue), slog.String("message_id", d.MessageId), slog.Int("attempt", attempt))
	switch {
	case err == nil:
		_ = d.Ack(false)
	case ctx.Err() != nil:
		_ = d.Nack(false, true)
	case errors.Is(err, ErrReject) || final:
		log.Error("message dead-lettered", slog.String("error", err.Error()))
		_ = d.Nack(false, false)
	default:
		log.Warn("message will be retried", slog.String("error", err.Error()), slog.String("delay", retryDelay.String()))
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if perr := c.retry.publishRetry(pctx, c.cfg.Queue, d.MessageId, d.Body, attempt+1); perr != nil {
			// Отложить не удалось: возвращаем в очередь сразу, но с паузой, чтобы не крутить цикл.
			log.Warn("retry publish failed", slog.String("error", perr.Error()))
			time.Sleep(time.Second)
			_ = d.Nack(false, true)
			return
		}
		_ = d.Ack(false)
	}
}
