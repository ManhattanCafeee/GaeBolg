package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var releaseLockLua = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("del", KEYS[1])
else
	return 0
end
`)

// RedisLocker implements xhs.DistLocker using Redis SETNX + Lua compare-and-delete.
type RedisLocker struct {
	rx *redis.Client
}

// NewRedisLocker creates a RedisLocker backed by rx.
func NewRedisLocker(rx *redis.Client) *RedisLocker {
	return &RedisLocker{rx: rx}
}

func (l *RedisLocker) TryLock(ctx context.Context, key string, ttl time.Duration) (func(context.Context) error, bool, error) {
	if l == nil || l.rx == nil {
		return func(context.Context) error { return nil }, true, nil
	}
	token := uuid.New().String()
	ok, err := l.rx.SetNX(ctx, key, token, ttl).Result()
	if err != nil || !ok {
		return nil, false, err
	}
	unlock := func(uCtx context.Context) error {
		return releaseLockLua.Run(uCtx, l.rx, []string{key}, token).Err()
	}
	return unlock, true, nil
}
