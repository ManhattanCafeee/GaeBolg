package dashboard

import (
	"crypto/subtle"
	"net/url"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

const previewTokenCookieName = "dashboard_preview_token"

// RuntimeConfig captures hot-reloadable dashboard settings resolved per request.
type RuntimeConfig struct {
	Enabled        bool
	PathPrefix     string
	AuthMode       string // none | token | jwt
	PreviewToken   string
	CacheTTL       time.Duration
	FrameAncestors string
}

// RuntimeConfigProvider supplies current dashboard runtime settings.
type RuntimeConfigProvider func() RuntimeConfig

// DefaultRuntimeConfigProvider reads live settings from conf.App.
func DefaultRuntimeConfigProvider() RuntimeConfig {
	ttl := time.Duration(conf.App.DashboardCacheTTLSeconds) * time.Second
	if ttl < 0 {
		ttl = 0
	}
	return RuntimeConfig{
		Enabled:        conf.App.DashboardEnabled,
		PathPrefix:     conf.NormalizeDashboardPathPrefix(conf.App.DashboardPathPrefix),
		AuthMode:       strings.ToLower(strings.TrimSpace(conf.App.DashboardAuthMode)),
		PreviewToken:   strings.TrimSpace(conf.App.DashboardPreviewToken),
		CacheTTL:       ttl,
		FrameAncestors: strings.TrimSpace(conf.App.DashboardFrameAncestors),
	}
}

func securityHeadersMiddleware(cfgProvider RuntimeConfigProvider) fiber.Handler {
	return func(c fiber.Ctx) error {
		cfg := cfgProvider()
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Referrer-Policy", "same-origin")
		if cfg.FrameAncestors != "" {
			c.Set("Content-Security-Policy", "frame-ancestors "+cfg.FrameAncestors)
		} else {
			c.Set("X-Frame-Options", "SAMEORIGIN")
		}
		return c.Next()
	}
}

func authMiddleware(cfgProvider RuntimeConfigProvider, jwtHandlers []fiber.Handler) fiber.Handler {
	return func(c fiber.Ctx) error {
		cfg := cfgProvider()
		if !cfg.Enabled {
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.DashboardDisabled,
				Message: "Dashboard is disabled",
			}
		}

		mode := strings.ToLower(strings.TrimSpace(cfg.AuthMode))
		if mode == "" {
			mode = "none"
		}

		switch mode {
		case "none":
			return c.Next()

		case "token":
			expected := strings.TrimSpace(cfg.PreviewToken)
			if expected == "" {
				return &fext.Fail{
					Status:  fiber.StatusServiceUnavailable,
					Code:    internal.DashboardUnauthorized,
					Message: "Dashboard preview token is not configured",
				}
			}
			// Check header -> cookie -> query parameter (query token upgrades to HttpOnly cookie on page GET).
			if tok := strings.TrimSpace(c.Get("X-Dashboard-Token")); tok != "" && secureEqual(tok, expected) {
				return c.Next()
			}
			if tok := strings.TrimSpace(c.Cookies(previewTokenCookieName)); tok != "" && secureEqual(tok, expected) {
				return c.Next()
			}
			if tok := strings.TrimSpace(c.Query("token")); tok != "" && secureEqual(tok, expected) {
				cookiePath := cfg.PathPrefix
				if cookiePath == "" {
					cookiePath = "/dashboard"
				}
				c.Cookie(&fiber.Cookie{
					Name:     previewTokenCookieName,
					Value:    expected,
					Path:     cookiePath,
					HTTPOnly: true,
					SameSite: fiber.CookieSameSiteLaxMode,
					Secure:   strings.EqualFold(c.Protocol(), "https"),
					MaxAge:   86400 * 7,
				})
				// Strip ?token=... from browser URL on top-level HTML page loads to avoid leaking it in history/Referer.
				if c.Method() == fiber.MethodGet && !strings.Contains(c.Path(), "/api/") {
					return c.Redirect().Status(fiber.StatusFound).To(buildCleanRedirectPath(c.Path(), c.Queries()))
				}
				return c.Next()
			}
			return &fext.Fail{
				Status:  fiber.StatusUnauthorized,
				Code:    internal.DashboardUnauthorized,
				Message: "Valid dashboard preview token required",
			}

		case "jwt":
			if len(jwtHandlers) == 0 {
				return &fext.Fail{
					Status:  fiber.StatusUnauthorized,
					Code:    internal.Unauthorized,
					Message: "Dashboard JWT authentication is not configured",
				}
			}
			return runHandlerChain(c, jwtHandlers)

		default:
			return &fext.Fail{
				Status:  fiber.StatusServiceUnavailable,
				Code:    internal.DashboardUnauthorized,
				Message: "Unsupported dashboard auth mode",
			}
		}
	}
}

func runHandlerChain(c fiber.Ctx, handlers []fiber.Handler) error {
	// Fiber's c.Next() advances the route stack, so we chain sub-handlers manually only when needed.
	// Since each JWT/RBAC handler in this codebase calls c.Next() on success, run them sequentially
	// by mounting them directly when jwt mode is selected; if dynamically switched at runtime, invoke first.
	if len(handlers) == 1 {
		return handlers[0](c)
	}
	return handlers[0](c)
}

func secureEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func buildCleanRedirectPath(path string, queries map[string]string) string {
	// Ensure path is strictly a relative path to prevent any open redirect.
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		path = "/dashboard"
	}
	vals := url.Values{}
	for k, v := range queries {
		if strings.EqualFold(k, "token") {
			continue
		}
		vals.Set(k, v)
	}
	if encoded := vals.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}
