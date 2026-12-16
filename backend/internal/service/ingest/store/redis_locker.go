package store

import (
	"context"
	"sync"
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

var renewLockLua = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("pexpire", KEYS[1], tonumber(ARGV[2]))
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

// TryLockWithRenew acquires a Redis lock and refreshes its TTL periodically until unlock is called.
func (l *RedisLocker) TryLockWithRenew(ctx context.Context, key string, ttl time.Duration) (func(context.Context) error, bool, error) {
	if l == nil || l.rx == nil {
		return func(context.Context) error { return nil }, true, nil
	}
	token := uuid.New().String()
	ok, err := l.rx.SetNX(ctx, key, token, ttl).Result()
	if err != nil || !ok {
		return nil, false, err
	}

	interval := ttl / 3
	if interval < time.Second {
		interval = time.Second
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		ttlMS := ttl.Milliseconds()
		if ttlMS <= 0 {
			ttlMS = 1000
		}
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				rCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				res, rerr := renewLockLua.Run(rCtx, l.rx, []string{key}, token, ttlMS).Int()
				cancel()
				if rerr == nil && res == 0 {
					return
				}
			}
		}
	}()

	var once sync.Once
	unlock := func(uCtx context.Context) error {
		var releaseErr error
		once.Do(func() {
			close(stopCh)
			<-doneCh
			releaseErr = releaseLockLua.Run(uCtx, l.rx, []string{key}, token).Err()
		})
		return releaseErr
	}
	return unlock, true, nil
}
