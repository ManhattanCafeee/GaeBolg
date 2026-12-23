package dashboard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

const cacheKeyPrefix = "dashboard:cache:v1:"

// SnapshotCache stores serialized JSON responses for short-TTL dashboard query caching.
type SnapshotCache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
}

// RedisCache implements SnapshotCache using Redis with fail-open semantics at call sites.
type RedisCache struct {
	rx *redis.Client
}

// NewRedisCache creates a Redis-backed SnapshotCache. Returns nil when rx is nil.
func NewRedisCache(rx *redis.Client) *RedisCache {
	if rx == nil {
		return nil
	}
	return &RedisCache{rx: rx}
}

func (c *RedisCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if c == nil || c.rx == nil {
		return nil, false, nil
	}
	b, err := c.rx.Get(ctx, cacheKeyPrefix+key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

func (c *RedisCache) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	if c == nil || c.rx == nil || ttl <= 0 {
		return nil
	}
	return c.rx.Set(ctx, cacheKeyPrefix+key, val, ttl).Err()
}

func buildCacheKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func getCachedJSON(ctx context.Context, cache SnapshotCache, key string) ([]byte, bool) {
	if cache == nil {
		return nil, false
	}
	raw, hit, err := cache.Get(ctx, key)
	if err != nil {
		log.Printf("[srv][dashboard] cache get failed (fail-open): %v", err)
		return nil, false
	}
	return raw, hit
}

func setCachedJSON(ctx context.Context, cache SnapshotCache, key string, val []byte, ttl time.Duration) {
	if cache == nil || ttl <= 0 {
		return
	}
	if err := cache.Set(ctx, key, val, ttl); err != nil {
		log.Printf("[srv][dashboard] cache set failed (ignored): %v", err)
	}
}
