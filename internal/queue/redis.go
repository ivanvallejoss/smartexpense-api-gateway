package queue

import (
	"context"

	"github.com/redis/go-redis/v9"
)

// Queue is the contract for publishing messages to a broker.
// The handler depends on this interface, never on RedisQueue directly —
// this allows tests to inject a mock without a real Redis instance.
type Queue interface {
	Publish(ctx context.Context, payload []byte) error
}

// Pinger is segregated from Queue intentionally.
// The health handler only needs to verify connectivity — it should not
// have access to Publish. Keeping interfaces minimal is a Go idiom.
type Pinger interface {
	Ping(ctx context.Context) error
}

// RedisQueue implements both Queue and Pinger using a Redis list.
// Go writes to "smartexpense:incoming" — the Python Bridge reads from it.
// See `docs/decisions/001-arq-serialization-constraints` for why we use a plain list instead of writing to arq:queue directly.
type RedisQueue struct {
	client    *redis.Client
	queueName string
}

func NewRedisQueue(client *redis.Client, queueName string) *RedisQueue {
	return &RedisQueue{
		client:    client,
		queueName: queueName,
	}
}

func (r *RedisQueue) Publish(ctx context.Context, payload []byte) error {
	return r.client.LPush(ctx, r.queueName, payload).Err()
}

func (r *RedisQueue) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}
