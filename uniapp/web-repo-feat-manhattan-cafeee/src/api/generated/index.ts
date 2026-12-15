import adapterUniapp from '@alova/adapter-uniapp'
import { createAlova } from 'alova'
import { createApis, mountApis, withConfigType } from './createApis'
import { ApiError } from './error'
import { useAuthStore } from '@/stores/auth'

export const API_BASE_URL = import.meta.env.VITE_API_BASE_URL

function readAuthFromStorage() {
  try {
    const raw = uni.getStorageSync('token')
    if (!raw) return null
    return JSON.parse(raw)
  } catch {
    return null
  }
}

function clearAuthAndRedirect() {
  try {
    useAuthStore().logout()
  } catch { /* ignore */ }
  const pages = getCurrentPages()
  const currentPath = pages.length > 0 ? `/${pages[pages.length - 1].route}` : ''
  if (currentPath !== '/pages/login/index') {
    uni.reLaunch({ url: '/pages/login/index' })
  }
}

let refreshPromise: Promise<boolean> | null = null

async function tryRefreshToken(): Promise<boolean> {
  if (refreshPromise) return refreshPromise
  refreshPromise = (async () => {
    try {
      const auth = readAuthFromStorage()
      if (!auth?.refreshToken || !auth?.userId) return false
      const resp = await Apis.aAuth.AdminAuth__refresh({
        data: { user_id: auth.userId, refresh_token: auth.refreshToken },
      })
      if (!resp) return false
      const newAuth = {
        ...auth,
        token: resp.token,
        refreshToken: resp.refresh_token || auth.refreshToken,
        expiresAt: Date.now() + (resp.expires_in || 86400) * 1000,
      }
      uni.setStorageSync('token', JSON.stringify(newAuth))
      const authStore = useAuthStore()
      authStore.state = newAuth
      return true
    } catch {
      return false
    }
  })()
  try {
    return await refreshPromise
  } finally {
    refreshPromise = null
  }
}

function extractBizData(raw: unknown): unknown {
  if (typeof raw === 'string') {
    try {
      raw = JSON.parse(raw)
    } catch {
      return raw
    }
  }
  if (!raw || typeof raw !== 'object') return raw
  const body = raw as { code?: string; data?: unknown; message?: string }
  if (body.code && body.code !== '0') {
    throw new ApiError(body.code, body.message || '', body.data)
  }
  return body.data !== undefined ? body.data : raw
}

function isRefreshRequest(method: unknown): boolean {
  if (!method || typeof method !== 'object') return false
  const m = method as Record<string, unknown>
  const config = m.config as Record<string, unknown> | undefined
  const url = (config?.url || m.url || '') as string
  return url.includes('/auth/refresh')
}

function isAuthRequest(method: unknown): boolean {
  if (!method || typeof method !== 'object') return false
  const m = method as Record<string, unknown>
  const config = m.config as Record<string, unknown> | undefined
  const url = (config?.url || m.url || '') as string
  return url.includes('/auth/signin')
}

export const alovaInstance = createAlova({
  baseURL: API_BASE_URL,
  ...adapterUniapp(),
  beforeRequest(method) {
    try {
      const auth = readAuthFromStorage()
      if (auth?.token) {
        method.config.headers.Authorization = `Bearer ${auth.token}`
      }
      if (auth?.userId) {
        method.config.headers['X-User-ID'] = String(auth.userId)
      }
      // Multi-store switching: inject active store ID
      try {
        const activeStoreId = uni.getStorageSync('activeStoreId')
        if (activeStoreId) {
          method.config.headers['X-Active-Store-ID'] = String(activeStoreId)
        }
      } catch { /* ignore */ }
    } catch { /* ignore */ }
  },
  cacheFor: null,
  responded: {
    async onSuccess(response, method) {
      const status = (response as any)?.statusCode || (response as any)?.status
      if (status === 401) {
        if (isAuthRequest(method)) {
          const rawData = (response as any)?.data
          return extractBizData(rawData)
        }
        if (isRefreshRequest(method)) {
          clearAuthAndRedirect()
          throw new Error('Session expired')
        }
        const refreshed = await tryRefreshToken()
        if (refreshed) {
          return method.send()
        }
        clearAuthAndRedirect()
        throw new Error('Session expired')
      }
      const rawData = (response as any)?.data
      if (typeof status === 'number' && status >= 400) {
        extractBizData(rawData) // throws ApiError when a business error code is present; otherwise report by HTTP status
        throw new ApiError(`http.${status}`, `Request failed (HTTP ${status})`)
      }
      return extractBizData(rawData)
    },
    async onError(error, method) {
      const status = (error as any)?.statusCode || (error as any)?.status
      if (status === 401) {
        if (isAuthRequest(method)) {
          throw error
        }
        if (isRefreshRequest(method)) {
          clearAuthAndRedirect()
          throw error
        }
        const refreshed = await tryRefreshToken()
        if (refreshed) {
          return method.send()
        }
        clearAuthAndRedirect()
      }
      throw error
    },
  },
})

export const $$userConfigMap = withConfigType({})

const Apis = createApis(alovaInstance, $$userConfigMap)

mountApis(Apis)

export default Apis
