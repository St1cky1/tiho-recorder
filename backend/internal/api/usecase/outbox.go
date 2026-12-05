package usecase

import (
	"context"
	"strconv"
	"time"
)

// OutboxRelay переносит события из outbox в брокер. Порядок внутри пачки сохраняется:
// на первой ошибке публикация пачки останавливается, остаток уйдёт в следующий раз.
// Доставка «хотя бы один раз»: потребитель отсекает повторы по message_id.
type OutboxRelay struct {
	store OutboxStore
	pub   Publisher
	now   func() time.Time
}

// NewOutboxRelay создаёт relay. now == nil — системные часы.
func NewOutboxRelay(store OutboxStore, pub Publisher, now func() time.Time) *OutboxRelay {
	if now == nil {
		now = time.Now
	}
	return &OutboxRelay{store: store, pub: pub, now: now}
}

// PublishBatch публикует до limit событий и возвращает число опубликованных.
func (o *OutboxRelay) PublishBatch(ctx context.Context, limit int) (int, error) {
	published := 0
	var pubErr error
	err := o.store.InTx(ctx, func(s OutboxStore) error {
		msgs, err := s.LockUnpublished(ctx, limit)
		if err != nil {
			return err
		}
		var done []int64
		for _, m := range msgs {
			if err := o.pub.Publish(ctx, m.Topic, strconv.FormatInt(m.ID, 10), m.Payload); err != nil {
				pubErr = err
				// Текст ошибки брокера не содержит данных записей: только причина отказа.
				if err := s.MarkFailed(ctx, m.ID, truncate(err.Error(), 500)); err != nil {
					return err
				}
				break
			}
			done = append(done, m.ID)
		}
		if len(done) == 0 {
			return nil
		}
		published = len(done)
		return s.MarkPublished(ctx, done, o.now().UTC())
	})
	if err != nil {
		return 0, err
	}
	return published, pubErr
}

// Cleanup удаляет опубликованные события старше недели.
func (o *OutboxRelay) Cleanup(ctx context.Context) (int64, error) {
	return o.store.DeletePublished(ctx, o.now().UTC().Add(-7*24*time.Hour))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
