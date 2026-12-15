import { defineStore } from 'pinia'
import Apis from '@/api/generated'

interface UserInfo {
  id: number
  username: string
  name: string
  phone: string
  store_id: number
  store_ids: number[]
  stores: Array<{ id: number, name: string }>
  roles: { id: number, name: string, slug: string }[]
  last_login: number
  last_ip: string
  status: number | string
  avatar_url?: string
  wx_nickname?: string
}

function readPersisted(): UserInfo | null {
  try {
    const raw = uni.getStorageSync('user')
    if (!raw)
      return null
    return JSON.parse(raw)
  }
  catch {
    return null
  }
}

export const useUserStore = defineStore('user', () => {
  const info = ref<UserInfo | null>(readPersisted())

  const isStaff = computed(() => {
    if (!info.value)
      return false
    return info.value.store_id > 0
  })

  const storeID = computed(() => info.value?.store_id ?? 0)

  // Active store selection for multi-store users
  const activeStoreId = ref<number | null>(null)

  // Initialize from storage
  try {
    const raw = uni.getStorageSync('activeStoreId')
    if (raw !== null && raw !== undefined && raw !== '') {
      const parsed = Number(raw)
      if (!Number.isNaN(parsed))
        activeStoreId.value = parsed
    }
  }
  catch { /* ignore */ }

  // Watch and persist
  watch(activeStoreId, (v) => {
    if (v === null)
      uni.removeStorageSync('activeStoreId')
    else uni.setStorageSync('activeStoreId', String(v))
  })

  // Effective store ID: active selection takes precedence over default store_id
  const effectiveStoreID = computed(() => activeStoreId.value ?? info.value?.store_id ?? 0)

  // Display label for current store selection
  const storeLabel = computed(() => {
    if (activeStoreId.value === null)
      return 'All Stores'
    const s = info.value?.stores?.find(s => s.id === activeStoreId.value)
    return s?.name || `Store #${activeStoreId.value}`
  })

  // Whether the user has multiple stores (show selector)
  const hasMultipleStores = computed(() => (info.value?.store_ids?.length ?? 0) > 1)

  // Reset stale active store when user's store assignments change
  watch(() => info.value?.stores, (stores) => {
    if (activeStoreId.value !== null && stores && !stores.some(s => s.id === activeStoreId.value)) {
      activeStoreId.value = null
    }
  })

  async function fetchMe() {
    const data = await Apis.aAuth.Auth__me({})
    info.value = {
      id: data.id,
      username: data.username,
      name: data.name,
      phone: data.phone,
      store_id: data.store_id ?? 0,
      store_ids: data.store_ids || [],
      stores: (data.stores || []) as Array<{ id: number, name: string }>,
      roles: (data.roles || []).map(r => ({ id: r.id, name: r.name, slug: r.slug })),
      last_login: data.last_login,
      last_ip: data.last_ip,
      status: data.status,
      avatar_url: data.avatar_url,
      wx_nickname: data.wx_nickname,
    }
    uni.setStorageSync('user', JSON.stringify(info.value))
    return data
  }

  return { info, isStaff, storeID, activeStoreId, effectiveStoreID, storeLabel, hasMultipleStores, fetchMe }
})
