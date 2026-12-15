<script setup lang="ts">
import { LogOut, Sun, Moon } from '@lucide/vue'
import { SidebarTrigger } from '@/components/ui/sidebar'

const { user } = useAuthState()
const route = useRoute()
const { darkMode } = useThemeMode()

const pageTitle = computed(() => {
  const map: Record<string, string> = {
    '/': 'Dashboard',
    '/store': 'Store Management',
    '/media': 'Media Management',
    '/role': 'Role Management',
    '/sys-user': 'User Management',
    '/ip-ban': 'IP Ban',
    '/system-config': 'System Configuration',
  }
  return map[route.path] || ''
})

defineEmits<{ logout: [] }>()
</script>

<template>
  <header class="flex h-14 items-center gap-2 border-b px-4">
    <SidebarTrigger />
    <h1 class="text-sm font-medium">{{ pageTitle }}</h1>
    <div class="flex-1" />
    <div class="flex items-center gap-2">
      <AppStoreSwitcher />
      <span class="text-sm text-muted-foreground">{{ user()?.name || user()?.username }}</span>
      <Button variant="ghost" size="icon-sm" aria-label="Toggle theme mode" @click="darkMode = !darkMode">
        <Sun v-if="darkMode" class="size-4" />
        <Moon v-else class="size-4" />
      </Button>
      <Button variant="ghost" size="icon-sm" aria-label="Sign Out" @click="$emit('logout')">
        <LogOut class="size-4" />
      </Button>
    </div>
  </header>
</template>
