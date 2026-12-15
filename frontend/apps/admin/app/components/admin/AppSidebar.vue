<script setup lang="ts">
import { LogOut } from '@lucide/vue'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from '@/components/ui/sidebar'
import type { Db_system_config } from '@ws/apisdk/lib/api/globals'
import { MENU_REGISTRY, DEFAULT_GROUP_ORDER, type MenuItemDef } from '~/config/menu-registry'

const route = useRoute()
const { hasPermission } = usePermissions()

const CONFIG_CACHE_KEY = 'sidebar_configs'
const cachedConfigs = ref<Db_system_config[] | null>(null)

try {
  const raw = sessionStorage.getItem(CONFIG_CACHE_KEY)
  if (raw) cachedConfigs.value = JSON.parse(raw) as Db_system_config[]
} catch {
  /* sessionStorage may be unavailable */
}

const { data: apiConfigs } = hasPermission('admin.view')
  ? useRequest(() => Apis.aRootSystemConfig.SystemConfig__list())
  : { data: ref(undefined) }

const configs = computed<Db_system_config[] | undefined>(
  () => (apiConfigs.value as Db_system_config[] | undefined) ?? cachedConfigs.value ?? undefined,
)

watch(
  () => apiConfigs.value,
  (fresh) => {
    if (fresh && Array.isArray(fresh)) {
      cachedConfigs.value = fresh as Db_system_config[]
      try {
        sessionStorage.setItem(CONFIG_CACHE_KEY, JSON.stringify(fresh))
      } catch {
        /* sessionStorage may be unavailable */
      }
    }
  },
)

function getConfigValue(configs: Db_system_config[] | undefined, key: string): string | undefined {
  return configs?.find((c) => c.config_key === key)?.config_value
}

const hiddenIds = computed(() => {
  const raw = getConfigValue(configs.value as Db_system_config[] | undefined, 'sidebar.hidden')
  return new Set(raw ? raw.split(',').map((s) => s.trim()) : [])
})

const groupOrder = computed(() => {
  const raw = getConfigValue(configs.value as Db_system_config[] | undefined, 'sidebar.order')
  if (!raw) return DEFAULT_GROUP_ORDER
  try {
    const parsed = JSON.parse(raw) as string[]
    // Existing DBs may still hold pre-translation group names (e.g. Chinese) that no longer
    // match the registry; fall back to defaults so the sidebar keeps rendering.
    const known = new Set(MENU_REGISTRY.map((i) => i.group))
    return parsed.every((g) => known.has(g)) ? parsed : DEFAULT_GROUP_ORDER
  } catch {
    return DEFAULT_GROUP_ORDER
  }
})

const menuGroups = computed(() => {
  const groups = new Map<string, MenuItemDef[]>()
  for (const item of MENU_REGISTRY) {
    if (hiddenIds.value.has(item.id)) continue
    if (!groups.has(item.group)) groups.set(item.group, [])
    groups.get(item.group)!.push(item)
  }
  return groupOrder.value.filter((g) => groups.has(g)).map((label) => ({ label, items: groups.get(label)! }))
})

function visibleItems(items: MenuItemDef[]) {
  return items.filter((i) => !i.perm || hasPermission(i.perm))
}

defineEmits<{ logout: [] }>()
</script>

<template>
  <Sidebar collapsible="icon">
    <SidebarHeader>
      <div class="flex items-center gap-2 px-2 py-1">
        <div
          class="flex size-8 items-center justify-center rounded-lg bg-primary text-primary-foreground text-sm font-bold"
        >
          BT
        </div>
        <span class="truncate text-sm font-semibold">Store Management System</span>
      </div>
    </SidebarHeader>
    <SidebarContent>
      <SidebarGroup v-for="group in menuGroups" :key="group.label">
        <SidebarGroupLabel>{{ group.label }}</SidebarGroupLabel>
        <SidebarGroupContent>
          <SidebarMenu>
            <SidebarMenuItem v-for="item in visibleItems(group.items)" :key="item.to">
              <SidebarMenuButton as-child :tooltip="item.label" :data-active="route.path === item.to || undefined">
                <NuxtLink :to="item.to">
                  <component :is="item.icon" />
                  <span>{{ item.label }}</span>
                </NuxtLink>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarGroupContent>
      </SidebarGroup>
    </SidebarContent>
    <SidebarFooter>
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton tooltip="Sign Out" @click="$emit('logout')">
            <LogOut />
            <span>Sign Out</span>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarFooter>
  </Sidebar>
</template>
