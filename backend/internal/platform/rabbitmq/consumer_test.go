package rabbitmq_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/testenv"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/rabbitmq"
)

func init() { rabbitmq.SetRetryDelay(200 * time.Millisecond) }

type seen struct {
	mu   sync.Mutex
	list []rabbitmq.Delivery
}

func (s *seen) add(d rabbitmq.Delivery) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, d)
	return len(s.list)
}

func (s *seen) get() []rabbitmq.Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]rabbitmq.Delivery(nil), s.list...)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// dlqCount — сколько сообщений лежит в DLQ очереди.
func dlqCount(t *testing.T, url, queue string) int {
	t.Helper()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	q, err := ch.QueueDeclarePassive(rabbitmq.DeadLetterQueue(queue), true, false, false, false, amqp.Table{amqp.QueueTypeArg: amqp.QueueTypeQuorum})
	if err != nil {
		t.Fatal(err)
	}
	return q.Messages
}

func run(t *testing.T, url string, attempts int, h rabbitmq.Handler) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	c := rabbitmq.NewConsumer(rabbitmq.ConsumerConfig{
		URL: url, App: "tiho-test", Queue: events.STTRequested, Prefetch: 1, MaxAttempts: attempts,
		Log: slog.New(slog.DiscardHandler),
	})
	done := make(chan struct{})
	go func() { c.Run(ctx, h); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	eventually(t, "consumer ready", c.Ready)
}

func publish(t *testing.T, url, id string) {
	t.Helper()
	pub := rabbitmq.NewPublisher(url, "tiho-test")
	defer func() { _ = pub.Close() }()
	if err := pub.Publish(t.Context(), events.STTRequested, id, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
}

func TestConsumerRetriesWithDelayThenAcks(t *testing.T) {
	url := testenv.RabbitMQ(t)
	var s seen
	run(t, url, 5, func(_ context.Context, d rabbitmq.Delivery) error {
		if s.add(d) < 3 {
			return errors.New("stt unavailable")
		}
		return nil
	})
	publish(t, url, "msg-1")
	eventually(t, "third attempt", func() bool { return len(s.get()) == 3 })
	time.Sleep(500 * time.Millisecond) // подтверждённое сообщение больше не приходит
	got := s.get()
	if len(got) != 3 {
		t.Fatalf("deliveries = %d", len(got))
	}
	for i, d := range got {
		if d.Attempt != i+1 || d.MessageID != "msg-1" || d.Final {
			t.Errorf("delivery %d = %+v", i, d)
		}
	}
	if n := dlqCount(t, url, events.STTRequested); n != 0 {
		t.Errorf("dlq = %d", n)
	}
}

func TestConsumerDeadLetters(t *testing.T) {
	url := testenv.RabbitMQ(t)
	var s seen
	run(t, url, 2, func(_ context.Context, d rabbitmq.Delivery) error {
		s.add(d)
		if d.MessageID == "poison" {
			return rabbitmq.ErrReject
		}
		return errors.New("still failing")
	})
	publish(t, url, "poison")
	publish(t, url, "flaky")
	eventually(t, "both in DLQ", func() bool { return dlqCount(t, url, events.STTRequested) == 2 })
	var poison, flaky []rabbitmq.Delivery
	for _, d := range s.get() {
		if d.MessageID == "poison" {
			poison = append(poison, d)
		} else {
			flaky = append(flaky, d)
		}
	}
	if len(poison) != 1 {
		t.Errorf("poison delivered %d times, want 1 (no retries)", len(poison))
	}
	if len(flaky) != 2 || flaky[0].Final || !flaky[1].Final {
		t.Errorf("flaky deliveries = %+v", flaky)
	}
}

func TestConsumerReturnsMessageOnShutdown(t *testing.T) {
	url := testenv.RabbitMQ(t)
	started := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	c := rabbitmq.NewConsumer(rabbitmq.ConsumerConfig{
		URL: url, App: "tiho-test", Queue: events.STTRequested, Prefetch: 1, MaxAttempts: 1,
		Log: slog.New(slog.DiscardHandler),
	})
	done := make(chan struct{})
	go func() {
		c.Run(ctx, func(ctx context.Context, _ rabbitmq.Delivery) error {
			close(started)
			<-ctx.Done() // долгая обработка, прерванная остановкой
			return ctx.Err()
		})
		close(done)
	}()
	eventually(t, "consumer ready", c.Ready)
	publish(t, url, "long")
	<-started
	cancel()
	<-done

	// Сообщение вернулось в очередь (не в DLQ, хотя попытка была последней) и достанется следующему.
	var s seen
	run(t, url, 1, func(_ context.Context, d rabbitmq.Delivery) error { s.add(d); return nil })
	eventually(t, "redelivery", func() bool { return len(s.get()) == 1 })
	if n := dlqCount(t, url, events.STTRequested); n != 0 {
		t.Errorf("dlq = %d", n)
	}
}
