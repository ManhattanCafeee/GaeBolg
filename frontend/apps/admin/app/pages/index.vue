<script setup lang="ts">
import { Pencil } from '@lucide/vue'

const ShortcutEditor = defineAsyncComponent(() => import('~/components/dashboard/ShortcutEditor.vue'))

definePageMeta({ auth: 'authenticated' as const })
useHead({ title: 'Dashboard' })

const authState = useAuthState()

const userName = computed(() => authState.user()?.name || authState.user()?.username || '')

const { activeShortcuts } = useDashboardShortcuts()
const editOpen = ref(false)
</script>

<template>
  <div class="space-y-6">
    <Card>
      <CardContent class="py-6">
        <h1 class="text-lg font-semibold">Welcome back, {{ userName }}</h1>
        <p class="mt-1 text-sm text-muted-foreground">
          Admin dashboard template · start from the left menu or the shortcuts below
        </p>
      </CardContent>
    </Card>

    <div>
      <div class="mb-4 flex items-center gap-2">
        <h2 class="text-base font-semibold">Shortcuts</h2>
        <Button variant="ghost" size="sm" @click="editOpen = true">
          <Pencil class="size-3.5" />
        </Button>
      </div>
      <div class="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-6">
        <NuxtLink
          v-for="s in activeShortcuts"
          :key="s.id"
          :to="s.to"
          class="flex items-center gap-3 rounded-xl border p-4 text-sm transition-colors hover:bg-muted/50"
        >
          <div class="flex size-10 items-center justify-center rounded-lg bg-primary/10 text-primary">
            <component :is="s.icon" class="size-5" />
          </div>
          <div>
            <p class="font-medium">{{ s.label }}</p>
            <p class="text-xs text-muted-foreground">{{ s.desc }}</p>
          </div>
        </NuxtLink>
      </div>
    </div>

    <ShortcutEditor v-model:open="editOpen" />
  </div>
</template>
