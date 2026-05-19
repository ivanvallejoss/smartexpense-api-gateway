package idempotency

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// ttl matches Telegram's maximum retry window.
	// After 24 hours, Telegram stops retrying a failed delivery.
	ttl = 24 * time.Hour

	keyPrefix = "idempotency"
)

// Checker verifies whether a key has been seen before.
// Implemented by RedisChecker in production and by a mock in tests.
type Checker interface {
	IsDuplicate(ctx context.Context, key string) (bool, error)
}

// RedisChecker implements Checker using Redis as the backing store.
type RedisChecker struct {
	client *redis.Client
}

func NewRedisChecker(client *redis.Client) *RedisChecker {
	return &RedisChecker{client: client}
}

// IsDuplicate returns true if the key was already seen within the TTL window.
// If the key is new, it is stored atomically before returning false.
//
// SetNX (Set if Not eXists) is used to make the check-and-set atomic.
// A non-atomic implementation (GET then SET) would allow duplicate processing
// if two requests with the same key arrive simultaneously.
func (r *RedisChecker) IsDuplicate(ctx context.Context, key string) (bool, error) {
	redisKey := fmt.Sprintf("%s:%s", keyPrefix, key)

	// SetNX returns true if the key was set (first time seen).
	// Returns false if the key already existed (duplicate).
	set, err := r.client.SetNX(ctx, redisKey, 1, ttl).Result()
	if err != nil {
		return false, fmt.Errorf("idempotency check failed for key %q: %w", key, err)
	}

	return !set, nil
}

func (r *RedisChecker) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}
