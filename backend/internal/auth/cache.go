package auth

import (
	"log"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
)

const (
	cacheTTL         = 5 * time.Minute
	emptySetSentinel = "__empty__"
)

func permCacheKey(slug string) string {
	return "rbac:perm:" + slug
}

func init() {
	GetGrantedPermissions = redisGetGrantedPermissions
}

// redisGetGrantedPermissions fetches permission slugs for the given role slugs.
// Priority: Redis SMEMBERS → DB fallback → cache write.
func redisGetGrantedPermissions(roleSlugs []string) []string {
	if len(roleSlugs) == 0 {
		return nil
	}

	var result []string
	var missRoles []string

	for _, slug := range roleSlugs {
		key := permCacheKey(slug)
		members, err := db.Rx.SMembers(db.Rc, key).Result()
		if err != nil || len(members) == 0 {
			missRoles = append(missRoles, slug)
			continue
		}
		for _, m := range members {
			if m != emptySetSentinel {
				result = append(result, m)
			}
		}
	}

	if len(missRoles) > 0 {
		dbPerms, err := loadRolePermissions(missRoles)
		if err != nil {
			return result
		}
		for slug, perms := range dbPerms {
			key := permCacheKey(slug)
			if len(perms) > 0 {
				args := make([]any, len(perms))
				for i, p := range perms {
					args[i] = p
				}
				db.Rx.SAdd(db.Rc, key, args...)
			} else {
				db.Rx.SAdd(db.Rc, key, emptySetSentinel)
			}
			db.Rx.Expire(db.Rc, key, cacheTTL)
			result = append(result, perms...)
		}
	}

	return result
}

func loadRolePermissions(slugs []string) (map[string][]string, error) {
	result := make(map[string][]string)
	var roles []db.Role
	tx := db.Tx.Preload("Permissions").Where("slug IN ?", slugs).Find(&roles)
	if tx.Error != nil {
		log.Printf("[cache] loadRolePermissions: %v", tx.Error)
		return nil, tx.Error
	}
	for _, r := range roles {
		perms := make([]string, len(r.Permissions))
		for i, p := range r.Permissions {
			perms[i] = p.Slug
		}
		result[r.Slug] = perms
	}
	// Mark slugs not found in DB as empty (prevents repeated misses).
	for _, slug := range slugs {
		if _, ok := result[slug]; !ok {
			result[slug] = nil
		}
	}
	return result, nil
}

// EvictPermCache removes a role's permission cache entry.
func EvictPermCache(roleSlug string) {
	db.Rx.Del(db.Rc, permCacheKey(roleSlug))
}
