package open

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	nonceKeyPrefix = "open:nonce:"
	rateKeyPrefix  = "open:rl:"
)

var rpmRateLimitScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
	redis.call('EXPIRE', KEYS[1], tonumber(ARGV[1]))
end
return count
`)

// RedisNonceStore implements NonceStore using Redis SET NX EX.
type RedisNonceStore struct {
	rx *redis.Client
}

func NewRedisNonceStore(rx *redis.Client) *RedisNonceStore {
	return &RedisNonceStore{rx: rx}
}

func (s *RedisNonceStore) CheckAndMark(ctx context.Context, appKey, nonce string, ttl time.Duration) (bool, error) {
	if s == nil || s.rx == nil {
		return false, fmt.Errorf("redis client is nil")
	}
	key := nonceKeyPrefix + appKey + ":" + nonce
	return s.rx.SetNX(ctx, key, "1", ttl).Result()
}

// RedisRateLimiter implements RateLimiter using a fixed 1-minute bucket counter in Redis.
type RedisRateLimiter struct {
	rx *redis.Client
}

func NewRedisRateLimiter(rx *redis.Client) *RedisRateLimiter {
	return &RedisRateLimiter{rx: rx}
}

func (r *RedisRateLimiter) Allow(ctx context.Context, appKey string, limitRPM int, now time.Time) (bool, int, int64, error) {
	if r == nil || r.rx == nil {
		return false, 0, 0, fmt.Errorf("redis client is nil")
	}
	bucket := now.Unix() / 60
	resetUnix := (bucket + 1) * 60
	ttlSecs := int(resetUnix - now.Unix())
	if ttlSecs <= 0 {
		ttlSecs = 1
	}
	// Add small buffer so the key never expires before the window ends.
	key := fmt.Sprintf("%s%s:%d", rateKeyPrefix, appKey, bucket)
	count, err := rpmRateLimitScript.Run(ctx, r.rx, []string{key}, ttlSecs+5).Int()
	if err != nil {
		return false, 0, resetUnix, err
	}
	if count > limitRPM {
		return false, 0, resetUnix, nil
	}
	return true, limitRPM - count, resetUnix, nil
}
