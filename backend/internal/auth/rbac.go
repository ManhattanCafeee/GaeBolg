package auth

import (
	"slices"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

// RequirePermission returns a middleware that checks if the authenticated
// user's roles grant at least one of the required permission slugs.
//
// The middleware must be placed after SecureJwt.Middleware so that
// CustomClaims are already available in c.Locals.
//
// The super_admin role gets automatic access to everything.
func RequirePermission(slugs ...string) fiber.Handler {
	return func(c fiber.Ctx) error {
		claims, ok := c.Locals(ctxKeyClaims).(*CustomClaims)
		if !ok {
			return &fext.Fail{Status: fiber.StatusUnauthorized, Code: "err.unauthorized"}
		}

		// super_admin bypasses all checks.
		for _, role := range claims.Roles {
			if role == "super_admin" {
				return c.Next()
			}
		}

		granted := GetGrantedPermissions(claims.Roles)

		for _, required := range slugs {
			if slices.ContainsFunc(granted, func(g string) bool {
				return matchPermission(g, required)
			}) {
				return c.Next()
			}
		}

		return &fext.Fail{Status: fiber.StatusForbidden, Code: "err.forbidden", Message: "Insufficient permissions"}
	}
}

// matchPermission checks whether a granted slug satisfies a required slug.
//
//   - "*"             matches everything (super_admin gate is separate)
//   - "store.*"       matches "store.create", "store.status", etc.
//   - exact match     always passes
func matchPermission(granted, required string) bool {
	if granted == "*" || granted == required {
		return true
	}
	if strings.HasSuffix(granted, ".*") {
		prefix := granted[:len(granted)-2]
		return strings.HasPrefix(required, prefix+".")
	}
	return false
}

// GetGrantedPermissions is replaced by cache.go:init() at startup.
// During P1 it was a nil-stub; from P2 onward it resolves via Redis + DB.
var GetGrantedPermissions = stubGetGrantedPermissions

func stubGetGrantedPermissions(_ []string) []string {
	return nil
}

// HasAnyPermission checks whether the user's role slugs grant at least one
// of the given permission slugs. This is a lightweight call suitable for
// handler-level field filtering (DTO masking).
//
// Unlike RequirePermission, this is not a middleware — it's a helper that
// returns a boolean based on the same permission resolution.
func HasAnyPermission(roleSlugs []string, slugs ...string) bool {
	for _, role := range roleSlugs {
		if role == "super_admin" {
			return true
		}
	}
	granted := GetGrantedPermissions(roleSlugs)
	for _, required := range slugs {
		if slices.ContainsFunc(granted, func(g string) bool {
			return matchPermission(g, required)
		}) {
			return true
		}
	}
	return false
}
