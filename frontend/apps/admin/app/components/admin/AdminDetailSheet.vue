<script setup lang="ts">
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetDescription } from '@/components/ui/sheet'
import type { Root_admin_out, Root_store_out } from '@ws/apisdk/lib/api/globals'
import { formatDateTime } from '@ws/apisdk/utils/format'

const _props = defineProps<{
  admin: Root_admin_out | null
}>()

const open = defineModel<boolean>('open')

const emit = defineEmits<{ edit: [admin: Root_admin_out] }>()

const { hasPermission } = usePermissions()
const { data: storesResp } = hasPermission('store.view')
  ? useRequest(() => Apis.aRootStore.Store__list())
  : { data: ref([]) }
const storeMap = computed(() => {
  const map: Record<number, string> = {}
  const list = extractData<Root_store_out>(storesResp.value)
  for (const s of list) {
    map[s.id!] = s.name!
  }
  return map
})
const storeNames = computed(() => {
  return _props.admin?.store_ids?.map((id: number) => storeMap.value[id] || String(id)) ?? []
})

function formatLoginTime(ts: number) {
  if (!ts) return '-'
  return formatDateTime(new Date(ts * 1000).toISOString())
}
</script>

<template>
  <Sheet :open="open" @update:open="open = $event">
    <SheetContent side="right" class="data-[side=right]:sm:max-w-md">
      <SheetHeader v-if="admin">
        <SheetTitle>{{ admin.name || admin.username }}</SheetTitle>
        <SheetDescription>User details</SheetDescription>
      </SheetHeader>

      <div v-if="admin" class="flex-1 min-h-0 overflow-y-auto mt-4 space-y-4 px-4 pb-4">
        <!-- Basic identity -->
        <div class="rounded-lg border bg-muted/30 p-3 space-y-2">
          <p class="text-xs font-medium text-muted-foreground">Basic identity</p>
          <div class="flex items-center gap-4 text-sm">
            <span class="text-muted-foreground"
              >ID <span class="font-mono text-foreground">{{ admin.id }}</span></span
            >
            <span class="text-muted-foreground"
              >Username <span class="font-medium text-foreground">{{ admin.username }}</span></span
            >
          </div>
          <p class="text-sm"><span class="text-muted-foreground">Name</span> {{ admin.name || '-' }}</p>
          <p class="text-sm">
            <span class="text-muted-foreground">WeChat OpenID</span>
            <span class="font-mono text-xs">{{ admin.wx_openid || '-' }}</span>
          </p>
        </div>

        <!-- Contact & permissions -->
        <div class="rounded-lg border p-3">
          <p class="text-xs font-medium text-muted-foreground mb-2">Contact & Permissions</p>
          <div class="grid grid-cols-2 gap-x-6 gap-y-2">
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Phone</p>
              <p class="text-sm">{{ admin.phone || '-' }}</p>
            </div>
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Status</p>
              <Badge :variant="admin.status === 'disabled' ? 'destructive' : 'default'" class="text-xs">
                {{ admin.status === 'disabled' ? 'Disabled' : 'Active' }}
              </Badge>
            </div>
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Store</p>
              <p class="text-sm">{{ storeNames.length ? storeNames.join(', ') : 'All' }}</p>
            </div>
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Role</p>
              <div class="flex flex-wrap gap-1">
                <Badge v-for="r in admin.roles" :key="r.id" variant="outline" class="text-xs">{{ r.name }}</Badge>
                <span v-if="!admin.roles?.length" class="text-xs text-muted-foreground">None</span>
              </div>
            </div>
          </div>
        </div>

        <!-- Sign-in info -->
        <div class="rounded-lg border p-3">
          <p class="text-xs font-medium text-muted-foreground mb-2">Sign-in Info</p>
          <div class="grid grid-cols-2 gap-x-6 gap-y-2">
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Last Sign-in</p>
              <p class="text-sm">{{ formatLoginTime(admin.last_login) }}</p>
            </div>
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">IP Address</p>
              <p class="text-sm font-mono">{{ admin.last_ip || '-' }}</p>
            </div>
          </div>
        </div>

        <!-- Remark -->
        <div v-if="admin.remark" class="rounded-lg border p-3">
          <p class="text-xs font-medium text-muted-foreground mb-1">Remark</p>
          <p class="text-sm">{{ admin.remark }}</p>
        </div>

        <!-- Timestamps -->
        <div class="rounded-lg border p-3">
          <p class="text-xs font-medium text-muted-foreground mb-2">Timestamps</p>
          <div class="grid grid-cols-2 gap-x-6 gap-y-2">
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Created At</p>
              <p class="text-sm">{{ formatDateTime(admin.created_at) }}</p>
            </div>
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Updated At</p>
              <p class="text-sm">{{ formatDateTime(admin.updated_at) }}</p>
            </div>
          </div>
        </div>

        <div class="pt-2">
          <Button class="w-full" @click="emit('edit', admin)"> Edit User </Button>
        </div>
      </div>
    </SheetContent>
  </Sheet>
</template>
