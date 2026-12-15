package internal

import (
	"context"
	"log"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/redis/go-redis/v9"
)

type LoginRateLimiter struct {
	redis          *redis.Client
	bans           *IpBanService
	enabled        bool
	maxAttempts    int
	windowDuration time.Duration
	blockDuration  time.Duration
}

type LoginRateLimitConfig struct {
	Enabled       bool
	MaxAttempts   int
	WindowSeconds int
	BlockSeconds  int
}

func NewLoginRateLimiter(redis *redis.Client, config LoginRateLimitConfig, bans *IpBanService) *LoginRateLimiter {
	if config.MaxAttempts <= 0 {
		config.MaxAttempts = 5
	}
	if config.WindowSeconds <= 0 {
		config.WindowSeconds = 900
	}
	if config.BlockSeconds <= 0 {
		config.BlockSeconds = 1800
	}
	return &LoginRateLimiter{
		redis:          redis,
		bans:           bans,
		enabled:        config.Enabled,
		maxAttempts:    config.MaxAttempts,
		windowDuration: time.Duration(config.WindowSeconds) * time.Second,
		blockDuration:  time.Duration(config.BlockSeconds) * time.Second,
	}
}

func (l *LoginRateLimiter) Middleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		ip := c.IP()
		ctx := c.Context()

		// The IP ban check always applies, regardless of the rate-limit switch
		if l.bans != nil && l.bans.IsBlocked(ctx, ip) {
			return &fext.Fail{Status: fiber.StatusTooManyRequests, Code: LoginIPBlocked, Message: "IP is banned, please try again later"}
		}

		if !l.enabled || l.redis == nil {
			return c.Next()
		}

		if l.isOverLimit(ctx, ip) {
			l.blockIP(ctx, ip)
			return &fext.Fail{Status: fiber.StatusTooManyRequests, Code: LoginThrottled, Message: "Too many sign-in attempts, please try again later"}
		}

		err := c.Next()
		if err != nil {
			l.incrementAttempts(ctx, ip)
		}
		return err
	}
}

func (l *LoginRateLimiter) isOverLimit(ctx context.Context, ip string) bool {
	count, err := l.redis.Get(ctx, loginAttemptPrefix+ip).Int()
	if err != nil {
		return false
	}
	return count >= l.maxAttempts
}

func (l *LoginRateLimiter) blockIP(ctx context.Context, ip string) {
	expiresAt := time.Now().Add(l.blockDuration)
	if l.bans == nil {
		l.setRedisBlock(ctx, ip, l.blockDuration)
		return
	}
	// Skip if an active ban already exists (concurrent window trigger), to avoid duplicate ip_bans rows
	if _, err := l.bans.FindActive(ip); err == nil {
		return
	}

	if err := l.bans.Block(ctx, ip, "Too many failed sign-in attempts (auto-banned by system)", &expiresAt, 0); err != nil {
		log.Printf("[LoginRateLimiter] persist ban failed for IP %s: %v, falling back to redis-only\n", ip, err)
		l.setRedisBlock(ctx, ip, l.blockDuration)
	}
}

func (l *LoginRateLimiter) setRedisBlock(ctx context.Context, ip string, ttl time.Duration) {
	if l.redis == nil {
		return
	}
	if err := l.redis.SetEx(ctx, loginBlockedPrefix+ip, "1", ttl).Err(); err != nil {
		log.Printf("[LoginRateLimiter] failed to block IP %s: %v\n", ip, err)
	}
}

func (l *LoginRateLimiter) incrementAttempts(ctx context.Context, ip string) {
	key := loginAttemptPrefix + ip
	script := redis.NewScript(`
		local count = redis.call('INCR', KEYS[1])
		redis.call('EXPIRE', KEYS[1], ARGV[1])
		return count
	`)
	if err := script.Run(ctx, l.redis, []string{key}, int(l.windowDuration.Seconds())).Err(); err != nil {
		log.Printf("[LoginRateLimiter] failed to increment attempts for %s: %v", key, err)
	}
}
