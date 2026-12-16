package open

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

const (
	localClientKey       = "open_api_client"
	maxNonceLength       = 128
	minNonceTTLSecs      = 360
	nonceTTLBoundaryPadS = 60
)

// ErrClientNotFound is returned by ClientStore when no OpenAPIClient matches appKey.
var ErrClientNotFound = errors.New("open api client not found")

// ClientRecord holds the persisted attributes of an Open API M2M client.
type ClientRecord struct {
	ID              uint
	Name            string
	AppKey          string
	AppSecretEnc    string
	AllowedChannels []string
	AllowedScopes   []string
	RateLimitRPM    int
	IPWhitelist     []string
	Status          db.OpenAPIClientStatus
}

// ClientContext is attached to c.Locals after successful M2M authentication.
type ClientContext struct {
	ID              uint
	Name            string
	AppKey          string
	AllowedChannels []string
	AllowedScopes   []string
	RateLimitRPM    int
}

// ClientStore abstracts persistence lookup for open_api_clients.
type ClientStore interface {
	GetByAppKey(ctx context.Context, appKey string) (*ClientRecord, error)
}

// NonceStore abstracts replay protection for (appKey, nonce) pairs.
type NonceStore interface {
	// CheckAndMark returns true if the nonce has not been seen before and was atomically recorded for ttl.
	CheckAndMark(ctx context.Context, appKey, nonce string, ttl time.Duration) (bool, error)
}

// RateLimiter abstracts per-client RPM rate limiting.
type RateLimiter interface {
	Allow(ctx context.Context, appKey string, limitRPM int, now time.Time) (allowed bool, remaining int, resetUnix int64, err error)
}

// RuntimeConfig holds gateway settings resolved per request.
type RuntimeConfig struct {
	Enabled             bool
	TimestampSkewSec    int
	DefaultRateLimitRPM int
	SecretEncKey        string
	SecretEncKeyErr     error
}

// RuntimeConfigProvider returns current gateway runtime configuration.
type RuntimeConfigProvider func() RuntimeConfig

// DefaultRuntimeConfigProvider reads current settings from conf.App.
func DefaultRuntimeConfigProvider() RuntimeConfig {
	encKey, err := conf.App.EffectiveOpenAPISecretEncKey()
	skew := conf.App.OpenAPITimestampSkewSeconds
	if skew <= 0 {
		skew = 300
	}
	rpm := conf.App.OpenAPIDefaultRateLimitRPM
	if rpm <= 0 {
		rpm = 120
	}
	return RuntimeConfig{
		Enabled:             conf.App.OpenAPIEnabled,
		TimestampSkewSec:    skew,
		DefaultRateLimitRPM: rpm,
		SecretEncKey:        encKey,
		SecretEncKeyErr:     err,
	}
}

// ClientFromCtx extracts the authenticated ClientContext set by AuthMiddleware.
func ClientFromCtx(c fiber.Ctx) *ClientContext {
	v, _ := c.Locals(localClientKey).(*ClientContext)
	return v
}

// AuthMiddleware verifies M2M HMAC-SHA256 signatures, timestamp skew, client status,
// IP whitelist, nonce replay protection, and per-client RPM rate limits.
func AuthMiddleware(
	cfgProvider RuntimeConfigProvider,
	clients ClientStore,
	nonces NonceStore,
	limiter RateLimiter,
	nowFn func() time.Time,
) fiber.Handler {
	if cfgProvider == nil {
		cfgProvider = DefaultRuntimeConfigProvider
	}
	if nowFn == nil {
		nowFn = time.Now
	}

	return func(c fiber.Ctx) error {
		cfg := cfgProvider()
		if !cfg.Enabled {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.OpenAPIDisabled,
				Message: "Open API gateway is disabled",
			}
		}

		appKey := strings.TrimSpace(c.Get(HeaderAppKey))
		tsRaw := strings.TrimSpace(c.Get(HeaderTimestamp))
		nonce := strings.TrimSpace(c.Get(HeaderNonce))
		sig := strings.TrimSpace(c.Get(HeaderSignature))
		if appKey == "" || tsRaw == "" || nonce == "" || sig == "" || len(nonce) > maxNonceLength {
			return &fext.Fail{
				Status:  fiber.StatusUnauthorized,
				Code:    internal.OpenAPIAuthMissing,
				Message: "Missing or invalid authentication headers (X-App-Key, X-Timestamp, X-Nonce, X-Signature)",
			}
		}

		ts, err := strconv.ParseInt(tsRaw, 10, 64)
		if err != nil {
			return &fext.Fail{
				Status:  fiber.StatusUnauthorized,
				Code:    internal.OpenAPITimestampInvalid,
				Message: "Invalid X-Timestamp header",
			}
		}
		now := nowFn()
		skew := int64(cfg.TimestampSkewSec)
		if skew <= 0 {
			skew = 300
		}
		diff := now.Unix() - ts
		if diff < -skew || diff > skew {
			return &fext.Fail{
				Status:  fiber.StatusUnauthorized,
				Code:    internal.OpenAPITimestampInvalid,
				Message: "Request timestamp is outside the allowed skew window",
			}
		}

		if clients == nil {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.OpenAPIAuthUnavailable,
				Message: "Open API client store is unavailable",
			}
		}
		rec, err := clients.GetByAppKey(c.Context(), appKey)
		if err != nil {
			if errors.Is(err, ErrClientNotFound) {
				return &fext.Fail{
					Status:  fiber.StatusUnauthorized,
					Code:    internal.OpenAPIClientInvalid,
					Message: "Unknown X-App-Key",
				}
			}
			return &fext.Fail{
				Status:  fiber.StatusInternalServerError,
				Code:    internal.OperationFailed,
				Message: "Failed to load Open API client",
				System:  err,
			}
		}
		if rec.Status != db.OpenAPIClientStatusActive {
			return &fext.Fail{
				Status:  fiber.StatusForbidden,
				Code:    internal.OpenAPIClientDisabled,
				Message: "Open API client is disabled",
			}
		}

		if len(rec.IPWhitelist) > 0 && !isIPAllowed(c.IP(), rec.IPWhitelist) {
			return &fext.Fail{
				Status:  fiber.StatusForbidden,
				Code:    internal.OpenAPIIPForbidden,
				Message: "Client IP is not allowed",
			}
		}

		if cfg.SecretEncKeyErr != nil || strings.TrimSpace(cfg.SecretEncKey) == "" {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.OpenAPIAuthUnavailable,
				Message: "Open API secret encryption key is not configured",
				System:  cfg.SecretEncKeyErr,
			}
		}
		appSecret, err := auth.DecryptString(rec.AppSecretEnc, auth.DeriveKey(cfg.SecretEncKey))
		if err != nil || appSecret == "" {
			return &fext.Fail{
				Status:  fiber.StatusInternalServerError,
				Code:    internal.OperationFailed,
				Message: "Failed to decrypt Open API client secret",
				System:  err,
			}
		}

		expectedSig := SignRequest(
			appSecret,
			c.Method(),
			c.Path(),
			string(c.Request().URI().QueryString()),
			tsRaw,
			nonce,
			c.Body(),
		)
		if !VerifySignature(expectedSig, sig) {
			return &fext.Fail{
				Status:  fiber.StatusUnauthorized,
				Code:    internal.OpenAPISignatureInvalid,
				Message: "Invalid request signature",
			}
		}

		// Check nonce replay only after signature succeeds so unauthenticated traffic cannot fill Redis.
		if nonces == nil {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.OpenAPIAuthUnavailable,
				Message: "Nonce replay protection store is unavailable",
			}
		}
		// Add boundary padding (>1s) so floored Unix-second skew edges cannot outlive the Redis nonce key.
		nonceTTLSecs := skew*2 + nonceTTLBoundaryPadS
		if nonceTTLSecs < minNonceTTLSecs {
			nonceTTLSecs = minNonceTTLSecs
		}
		fresh, err := nonces.CheckAndMark(c.Context(), rec.AppKey, nonce, time.Duration(nonceTTLSecs)*time.Second)
		if err != nil {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.OpenAPIAuthUnavailable,
				Message: "Nonce replay verification failed",
				System:  err,
			}
		}
		if !fresh {
			return &fext.Fail{
				Status:  fiber.StatusUnauthorized,
				Code:    internal.OpenAPINonceReplayed,
				Message: "Nonce has already been used",
			}
		}

		rpm := rec.RateLimitRPM
		if rpm <= 0 {
			rpm = cfg.DefaultRateLimitRPM
		}
		if rpm <= 0 {
			rpm = 120
		}
		if limiter == nil {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.OpenAPIAuthUnavailable,
				Message: "Rate limiter is unavailable",
			}
		}
		allowed, remaining, resetUnix, lerr := limiter.Allow(c.Context(), rec.AppKey, rpm, now)
		if lerr != nil {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.OpenAPIAuthUnavailable,
				Message: "Rate limiter unavailable",
				System:  lerr,
			}
		}
		c.Set("X-RateLimit-Limit", strconv.Itoa(rpm))
		c.Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		c.Set("X-RateLimit-Reset", strconv.FormatInt(resetUnix, 10))
		if !allowed {
			return &fext.Fail{
				Status:  fiber.StatusTooManyRequests,
				Code:    internal.OpenAPIRateLimited,
				Message: "Rate limit exceeded",
			}
		}

		c.Locals(localClientKey, &ClientContext{
			ID:              rec.ID,
			Name:            rec.Name,
			AppKey:          rec.AppKey,
			AllowedChannels: rec.AllowedChannels,
			AllowedScopes:   rec.AllowedScopes,
			RateLimitRPM:    rpm,
		})
		return c.Next()
	}
}

// RequireScope enforces that the authenticated Open API client possesses the required scope.
func RequireScope(scope string) fiber.Handler {
	return func(c fiber.Ctx) error {
		client := ClientFromCtx(c)
		if client == nil {
			return &fext.Fail{
				Status:  fiber.StatusUnauthorized,
				Code:    internal.Unauthorized,
				Message: "Missing authenticated client context",
			}
		}
		if !slices.Contains(client.AllowedScopes, scope) {
			return &fext.Fail{
				Status:  fiber.StatusForbidden,
				Code:    internal.OpenAPIScopeForbidden,
				Message: fmt.Sprintf("Client lacks required scope %q", scope),
			}
		}
		return c.Next()
	}
}

// ValidateIPWhitelistEntry validates a single IP address or CIDR prefix string.
func ValidateIPWhitelistEntry(entry string) error {
	s := strings.TrimSpace(entry)
	if s == "" {
		return fmt.Errorf("ip whitelist entry must not be empty")
	}
	if strings.Contains(s, "/") {
		if _, err := netip.ParsePrefix(s); err != nil {
			return fmt.Errorf("invalid CIDR %q: %w", s, err)
		}
		return nil
	}
	if _, err := netip.ParseAddr(s); err != nil {
		return fmt.Errorf("invalid IP address %q: %w", s, err)
	}
	return nil
}

func isIPAllowed(clientIP string, whitelist []string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, raw := range whitelist {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			if pfx, perr := netip.ParsePrefix(s); perr == nil && pfx.Contains(addr) {
				return true
			}
			continue
		}
		if target, aerr := netip.ParseAddr(s); aerr == nil && target.Unmap() == addr {
			return true
		}
	}
	return false
}

// resolveAuthorizedChannels validates requested channels against the client's allowed_channels list.
// When requested is empty, it defaults strictly to the client's allowed_channels (never widening scope).
func resolveAuthorizedChannels(requested, allowed []string) ([]string, error) {
	cleanAllowed := cleanCSVSlice(allowed)
	if len(cleanAllowed) == 0 {
		return nil, &fext.Fail{
			Status:  fiber.StatusForbidden,
			Code:    internal.OpenAPIChannelForbidden,
			Message: "Client has no authorized channels",
		}
	}
	cleanReq := cleanCSVSlice(requested)
	if len(cleanReq) == 0 {
		return cleanAllowed, nil
	}
	for _, ch := range cleanReq {
		if !slices.Contains(cleanAllowed, ch) {
			return nil, &fext.Fail{
				Status:  fiber.StatusForbidden,
				Code:    internal.OpenAPIChannelForbidden,
				Message: fmt.Sprintf("Client is not authorized to access channel %q", ch),
			}
		}
	}
	return cleanReq, nil
}

func parseCSVParam(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return cleanCSVSlice(strings.Split(raw, ","))
}

func cleanCSVSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
