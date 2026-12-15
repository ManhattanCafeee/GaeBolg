import { defineStore } from 'pinia'

interface TokenState {
  userId: number
  token: string
  refreshToken: string
  expiresAt: number
}

function calcExpireTime(token: string): number {
  const now = Date.now()
  try {
    const payload = token.split('.')[1].replace(/-/g, '+').replace(/_/g, '/')
    const binary = atob(payload)
    let json = ''
    for (let i = 0; i < binary.length; i++) {
      json += `%${(`00${binary.charCodeAt(i).toString(16)}`).slice(-2)}`
    }
    const exp = JSON.parse(decodeURIComponent(json)).exp
    if (exp)
      return exp * 1000
  }
  catch { /* ignore parse error */ }
  return now + 86400 * 1000
}

function readPersisted(): TokenState | null {
  try {
    const raw = uni.getStorageSync('token')
    if (!raw)
      return null
    return JSON.parse(raw)
  }
  catch {
    return null
  }
}

export const useAuthStore = defineStore('auth', () => {
  const state = ref<TokenState | null>(readPersisted())

  const isLoggedIn = computed(() => {
    if (!state.value)
      return false
    if (!state.value.token)
      return false
    return true
  })

  const tokenValue = computed(() => state.value?.token ?? '')

  function setState(resp: { id: number, token: string, refresh_token?: string, expires_in?: number }) {
    state.value = {
      userId: resp.id,
      token: resp.token,
      refreshToken: resp.refresh_token || '',
      expiresAt: calcExpireTime(resp.token),
    }
    uni.setStorageSync('token', JSON.stringify(state.value))
  }

  function logout() {
    state.value = null
    uni.removeStorageSync('token')
    uni.removeStorageSync('user')
  }

  return { state, isLoggedIn, tokenValue, setState, logout }
})
