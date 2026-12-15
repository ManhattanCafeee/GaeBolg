// Manages the user's active store selection. Persisted to localStorage under 'activeStoreId'.
// Returns:
//   activeStoreId: Ref<number | null> — null = all stores
//   availableStores: ComputedRef<{id: number, name: string}[]> — from /auth/me
//   setActiveStore(id: number | null): void
//   storeLabel: ComputedRef<string> — display label for current selection
import { useAuthState } from '../stores/authState'

const STORAGE_KEY = 'activeStoreId'

function parseStoredId(raw: string | null): number | null {
  if (raw === null) return null
  const parsed = Number(raw)
  return Number.isNaN(parsed) ? null : parsed
}

export function useActiveStore() {
  const { user } = useAuthState()

  const activeStoreId = useState<number | null>(STORAGE_KEY, () => {
    if (import.meta.client) {
      return parseStoredId(localStorage.getItem(STORAGE_KEY))
    }
    return null
  })

  watch(activeStoreId, (v) => {
    if (import.meta.client) {
      if (v === null) localStorage.removeItem(STORAGE_KEY)
      else localStorage.setItem(STORAGE_KEY, String(v))
    }
  })

  const availableStores = computed(() => {
    return user()?.stores || []
  })

  // Reset stale active store when the user's store assignments change
  watch(availableStores, (stores) => {
    if (activeStoreId.value !== null && !stores.some((s) => s.id === activeStoreId.value)) {
      activeStoreId.value = null
    }
  })

  const storeLabel = computed(() => {
    if (activeStoreId.value === null) return 'All Stores'
    const s = availableStores.value.find((s) => s.id === activeStoreId.value)
    return s?.name || `Store #${activeStoreId.value}`
  })

  function setActiveStore(id: number | null) {
    activeStoreId.value = id
  }

  return { activeStoreId, availableStores, storeLabel, setActiveStore }
}
