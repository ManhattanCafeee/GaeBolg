import { BizError } from '@ws-hmeqo/alova/lib'

let handling401 = false

export default defineNuxtPlugin(() => {
  const authState = useAuthState()
  const notify = useNotify()

  // global 401 interceptor: token expired → toast + logout + redirect
  eventSystem.subscribe('request:error', async ({ error }: { error: unknown }) => {
    if (!(error instanceof BizError)) return
    if (error.response?.status !== 401) return
    if (window.location.pathname === '/login') return
    if (handling401) return
    handling401 = true

    notify.error('Session expired, please sign in again')
    authState.logout()
    await navigateTo('/login')
    handling401 = false
  })

  defineAuthAdapter({
    url: { login: '/login', home: '/' },
    init: async () => {
      const token = authState.state()?.token
      if (!token) return
      try {
        const data = await Apis.aAuth
          .Auth__me({
            meta: { noMessage: () => true },
          })
          .send()
        authState.login({
          token,
          user: {
            id: data.id!,
            username: data.username!,
            name: data.name,
            store_id: data.store_id,
            store_ids: data.store_ids,
            stores: data.stores as { id: number; name: string }[] | undefined,
          },
          roles: data.roles as unknown as { id: number; name: string; slug: string; permissions: { slug: string }[] }[],
        })
      } catch {
        authState.logout()
      }
    },
    isAuthenticated: () => !!authState.user(),
    getPermissions: () => authState.permissions() ?? [],
    checkPermission: (permissions: string[], required: string | string[]) => {
      if (authState.roles().some((r: { slug: string }) => r.slug === 'super_admin')) return true
      const req = Array.isArray(required) ? required : [required]
      return req.every((p) =>
        permissions.some((g) => {
          if (g === '*' || g === p) return true
          if (g.endsWith('.*')) return p.startsWith(g.slice(0, -2) + '.')
          return false
        }),
      )
    },
  })
})
