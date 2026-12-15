import { getResponseData, toRequestInfo, toResponseInfo } from '@ws-hmeqo/alova/adapter/fetch'
import { createAlovaHandlers, createEventSystem, multipartBeforeRequest } from '@ws-hmeqo/alova/lib'
import { createAlova } from 'alova'
import fetchAdapter from 'alova/fetch'
import VueHook from 'alova/vue'
import { useAuthState } from '../../stores/authState'
import { createApis, mountApis, withConfigType } from './createApis'

export const eventSystem = createEventSystem()

const handlers = createAlovaHandlers(eventSystem.emit)

const AUTH_STORAGE_KEY = 'auth'

function readAuthFromStorage() {
  try {
    if (!import.meta.client) return null
    const stored = localStorage.getItem(AUTH_STORAGE_KEY)
    if (!stored) return null
    return JSON.parse(stored)
  } catch {
    return null
  }
}

function writeAuthToStorage(data: Record<string, unknown>) {
  try {
    localStorage.setItem(AUTH_STORAGE_KEY, JSON.stringify(data))
  } catch {
    /* ignore */
  }
}

let refreshPromise: Promise<boolean> | null = null

async function tryRefreshToken(): Promise<boolean> {
  if (refreshPromise) return refreshPromise

  refreshPromise = (async () => {
    try {
      const auth = readAuthFromStorage()
      if (!auth?.refreshToken || !auth?.userId) return false

      const baseURL = alovaInstance.options.baseURL || ''
      const resp = await fetch(`${baseURL}/root/api/v1/auth/refresh`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ user_id: auth.userId, refresh_token: auth.refreshToken }),
      })
      if (!resp.ok) return false

      const body = await resp.json()
      const data = body?.code === '0' && body?.data ? body.data : body

      writeAuthToStorage({
        ...auth,
        token: data.token,
        refreshToken: data.refresh_token,
      })
      try {
        const authState = useAuthState()
        authState.login({ token: data.token, refreshToken: data.refresh_token })
      } catch {
        /* best-effort: reactive state sync */
      }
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

/**
 * Read the stored token from localStorage
 * @returns {Object} {jwtToken, csrfToken}
 */
function getStoredTokens() {
  try {
    if (!import.meta.client) {
      return { jwtToken: null, csrfToken: null }
    }

    // Read the JWT token (from the auth object)
    const authData = localStorage.getItem('auth')
    let jwtToken: string | null = null
    if (authData) {
      try {
        const parsed = JSON.parse(authData)
        jwtToken = parsed?.token || null
      } catch {
        // JSON parse failed, ignore
      }
    }

    // Read the CSRF token
    const csrfToken = localStorage.getItem('csrfToken')

    return { jwtToken, csrfToken }
  } catch (error) {
    console.error('Failed to retrieve tokens from localStorage:', error)
    return { jwtToken: null, csrfToken: null }
  }
}

export const alovaInstance = createAlova({
  statesHook: VueHook,
  requestAdapter: fetchAdapter(),
  beforeRequest(method) {
    const headers = method.config.headers || {}

    const { jwtToken } = getStoredTokens()

    // // Attach the CSRF token
    // if (csrfToken) {
    //   Object.assign(headers, {
    //     'X-Csrftoken': csrfToken,
    //   })
    // }

    // Attach the JWT Authorization token
    if (jwtToken) {
      Object.assign(headers, {
        Authorization: `Bearer ${jwtToken}`,
      })
    }

    // Attach the active store ID (multi-store switching)
    const activeStoreId = import.meta.client ? localStorage.getItem('activeStoreId') : null
    if (activeStoreId) {
      Object.assign(headers, {
        'X-Active-Store-ID': activeStoreId,
      })
    }

    method.config.headers = headers
    const req = toRequestInfo(method)
    multipartBeforeRequest(req)
    handlers.beforeRequest(req)
  },
  cacheFor: null,
  responded: {
    async onSuccess(response, method) {
      if (response.status === 401) {
        const reqUrl = method.url
        if (!reqUrl.includes('/auth/refresh')) {
          const refreshed = await tryRefreshToken()
          if (refreshed) return method.send()
        }
      }

      const respData = await getResponseData(response)
      const unwrapped = respData?.code === '0' && respData?.data !== undefined ? respData.data : respData
      return handlers.onSuccess(toResponseInfo(response), toRequestInfo(method), unwrapped)
    },
    async onError(error, method) {
      return handlers.onError(error, toRequestInfo(method), await getResponseData(error.response))
    },
    onComplete(method) {
      return handlers.onComplete(toRequestInfo(method))
    },
  },
})

export const $$userConfigMap = withConfigType({})

const Apis = createApis(alovaInstance, $$userConfigMap)

mountApis(Apis)

export default Apis
