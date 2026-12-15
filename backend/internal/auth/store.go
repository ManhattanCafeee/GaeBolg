package auth

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

// GetStoreIDs returns all store IDs from JWT claims.
// Returns nil for admin/super_admin (no store restriction).
func GetStoreIDs(c fiber.Ctx) []uint {
	claims, ok := c.Locals(ctxKeyClaims).(*CustomClaims)
	if !ok || len(claims.StoreIDs) == 0 {
		return nil
	}
	// Fallback: even if a legacy/stale token carries both the super_admin role and
	// old store IDs, treat it as having no store restriction so store-scope
	// filtering never applies.
	for _, r := range claims.Roles {
		if r == "super_admin" {
			return nil
		}
	}
	return claims.StoreIDs
}

// GetStoreID is the legacy single-store helper.
// Returns the first store if any, else 0.
func GetStoreID(c fiber.Ctx) uint {
	ids := GetStoreIDs(c)
	if len(ids) == 0 {
		return 0
	}
	return ids[0]
}

// HasStoreAccess checks whether the user has access to the given storeID.
// Users with no store restriction always pass.
func HasStoreAccess(c fiber.Ctx, storeID uint) bool {
	ids := GetEffectiveStoreIDs(c)
	if len(ids) == 0 {
		return true
	}
	for _, id := range ids {
		if id == storeID {
			return true
		}
	}
	return false
}

// AssertStoreAccess checks whether the :storeId or :id path parameter
// is in the user's StoreIDs. Returns 403 on mismatch.
// Users without store restriction always pass.
func AssertStoreAccess(c fiber.Ctx) error {
	ids := GetEffectiveStoreIDs(c)
	if len(ids) == 0 {
		return nil
	}
	param := c.Params("storeId")
	if param == "" {
		param = c.Params("id")
	}
	paramID, err := strconv.ParseUint(param, 10, 64)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusForbidden, Code: "err.forbidden"}
	}
	for _, id := range ids {
		if uint(paramID) == id {
			return nil
		}
	}
	return &fext.Fail{Status: fiber.StatusForbidden, Code: "err.forbidden"}
}

// Context key for active store ID set by middleware.
const ctxKeyActiveStore = "active_store_id"

// ActiveStoreMiddleware reads X-Active-Store-ID header, validates it against
// the user's JWT StoreIDs, and stores it in context.
// No header → pass through (all stores remain active).
// Invalid header → 403.
func ActiveStoreMiddleware(c fiber.Ctx) error {
	header := c.Get("X-Active-Store-ID")
	if header == "" {
		return c.Next()
	}
	id, err := strconv.ParseUint(header, 10, 64)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: "err.invalid_store_id", Message: "Invalid store ID"}
	}
	if !HasStoreAccess(c, uint(id)) {
		return &fext.Fail{Status: fiber.StatusForbidden, Code: "err.forbidden", Message: "No access to this store"}
	}
	c.Locals(ctxKeyActiveStore, uint(id))
	return c.Next()
}

// GetActiveStoreID returns the narrowed store ID if set, or 0.
func GetActiveStoreID(c fiber.Ctx) uint {
	id, ok := c.Locals(ctxKeyActiveStore).(uint)
	if !ok {
		return 0
	}
	return id
}

// GetEffectiveStoreIDs returns the active store (if set and valid) as a single-element slice,
// otherwise returns all user StoreIDs from JWT.
// This is the replacement for GetStoreIDs in store-scoped list handlers.
func GetEffectiveStoreIDs(c fiber.Ctx) []uint {
	if id := GetActiveStoreID(c); id != 0 {
		return []uint{id}
	}
	return GetStoreIDs(c)
}
