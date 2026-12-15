import { MENU_REGISTRY, type MenuItemDef } from '~/config/menu-registry'

export type ShortcutDef = MenuItemDef

const DEFAULT_SHORTCUT_IDS = ['store', 'sys-user', 'role', 'media']

const STORAGE_KEY = 'dashboard-shortcuts'

function loadShortcutIds(): string[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const ids = JSON.parse(raw)
      if (Array.isArray(ids) && ids.every((id: unknown) => typeof id === 'string')) {
        return ids.filter((id: string) => MENU_REGISTRY.some((s) => s.id === id))
      }
    }
  } catch {
    /* ignore */
  }
  return [...DEFAULT_SHORTCUT_IDS]
}

function saveShortcutIds(ids: string[]) {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(ids))
}

// Shared module-level state — index.vue and ShortcutEditor.vue both depend on the same instance
const activeIds = ref<string[]>([])

export function useDashboardShortcuts() {
  const { hasPermission } = usePermissions()

  if (activeIds.value.length === 0) {
    activeIds.value = loadShortcutIds()
  }

  const activeShortcuts = computed(() => {
    return activeIds.value
      .map((id) => MENU_REGISTRY.find((s) => s.id === id))
      .filter((s): s is ShortcutDef => !!s && (!s.perm || hasPermission(s.perm)))
  })

  function setActiveIds(ids: string[]) {
    activeIds.value = ids.filter((id) => MENU_REGISTRY.some((s) => s.id === id))
    saveShortcutIds(activeIds.value)
  }

  function resetDefaults() {
    activeIds.value = [...DEFAULT_SHORTCUT_IDS]
    saveShortcutIds(activeIds.value)
  }

  return {
    activeIds,
    activeShortcuts,
    setActiveIds,
    resetDefaults,
  }
}
