import { BizError } from '@ws-hmeqo/alova/lib'
import type { Root_role_out, Root_auth_me_admin_out } from '../lib/api/globals'

export const useAuthSession = defineCachedFn(() => {
  const checkAuth = async () => {
    const { login, logout } = useAuthState()
    const { isAuthenticated } = useAuthPerms()
    await Apis.aAuth
      .Auth__me({ meta: { noMessage: (e: { response?: { status?: number } }) => e.response?.status === 401 } })
      .then((data: Root_auth_me_admin_out) =>
        login({
          userId: data.id,
          user: { id: data.id, username: data.username, name: data.name, store_id: data.store_id },
          roles: (data.roles as Root_role_out[]).map((r) => ({
            id: r.id,
            name: r.name,
            slug: r.slug,
            permissions: (r.permissions ?? []).map((p) => ({ slug: p.slug })),
          })),
        }),
      )
      .catch((err: unknown) => {
        if (!(err instanceof BizError)) return
        if (err.response.status === 401) logout()
      })
    return isAuthenticated.value
  }

  let authed = false
  const ensureAuth = () => {
    if (authed) return
    checkAuth().then((isAuthenticated) => {
      authed = isAuthenticated
    })
  }

  return {
    checkAuth,
    ensureAuth,
  }
})

export const useAuthPerms = defineCachedFn(() => {
  const perms = {
    isAuthenticated: computed(() => !!useAuthState().user()),
  }
  return perms
})

function matchPermission(granted: string, required: string): boolean {
  if (granted === '*' || granted === required) return true
  if (granted.endsWith('.*')) {
    return required.startsWith(granted.slice(0, -2) + '.')
  }
  return false
}

export function usePermissions() {
  const state = useAuthState()
  const permissions = computed(() => state.permissions())
  const roles = computed(() => state.roles())

  function isSuperAdmin(): boolean {
    return roles.value.some((r) => r.slug === 'super_admin')
  }

  function hasPermission(slug: string): boolean {
    if (isSuperAdmin()) return true
    return permissions.value.some((p) => matchPermission(p, slug))
  }

  function hasAnyPermission(slugs: string[]): boolean {
    if (isSuperAdmin()) return true
    return slugs.some((s) => hasPermission(s))
  }

  function hasAllPermissions(slugs: string[]): boolean {
    if (isSuperAdmin()) return true
    return slugs.every((s) => hasPermission(s))
  }

  return { permissions, hasPermission, hasAnyPermission, hasAllPermissions, isSuperAdmin }
}
