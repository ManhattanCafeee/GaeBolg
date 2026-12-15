export interface AuthStateResp {
  token: string
  refreshToken?: string
  userId?: number
  user?: {
    id: number
    username: string
    name?: string
    store_id?: number
    store_ids?: number[]
    stores?: Array<{ id: number; name: string }>
  }
  roles?: Array<{
    id: number
    name: string
    slug: string
    permissions: Array<{ slug: string }>
  }>
  permissions?: string[]
}

const STORAGE_KEY = 'auth'

function flattenPermissions(roles: AuthStateResp['roles']): string[] {
  if (!roles) return []
  const set = new Set<string>()
  for (const role of roles) {
    for (const p of role.permissions || []) {
      set.add(p.slug)
    }
  }
  return Array.from(set)
}

export const useAuthState = defineCachedFn(() => {
  const state = useState<AuthStateResp | null>('auth', () => null)

  // Initialize: read from localStorage
  if (import.meta.client) {
    try {
      const stored = localStorage.getItem(STORAGE_KEY)
      if (stored) {
        const parsed = JSON.parse(stored) as AuthStateResp
        // Backward compatibility: flatten roles into permissions when permissions is missing
        if (parsed.roles && !parsed.permissions) {
          parsed.permissions = flattenPermissions(parsed.roles)
        }
        state.value = parsed
      }
    } catch (error) {
      console.error('Failed to load auth from localStorage:', error)
    }
  }

  // Watch state changes and sync to localStorage
  watch(state, (v) => {
    if (import.meta.client) {
      try {
        if (v) {
          localStorage.setItem(STORAGE_KEY, JSON.stringify(v))
        } else {
          localStorage.removeItem(STORAGE_KEY)
        }
      } catch (error) {
        console.error('Failed to save auth to localStorage:', error)
      }
    }
  })

  const actions = {
    state() {
      return state.value
    },
    stateChecked() {
      if (!state.value) throw new Error('Auth state is not set')
      return state.value
    },
    login(_state: Partial<AuthStateResp>) {
      if (_state.roles && !_state.permissions) {
        _state.permissions = flattenPermissions(_state.roles)
      }
      state.value = { ...state.value, ..._state } as AuthStateResp
    },
    logout() {
      state.value = null
    },

    user() {
      return state.value?.user
    },
    userChecked() {
      if (!state.value?.user) throw new Error('User is not logged in')
      return state.value?.user || null
    },
    isSelf(userId: number) {
      return state.value?.user?.id === userId
    },

    permissions() {
      return state.value?.permissions ?? []
    },
    roles() {
      return state.value?.roles ?? []
    },
  }
  return actions
})
