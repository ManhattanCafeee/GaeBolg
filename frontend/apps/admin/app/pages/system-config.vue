<script setup lang="ts">
import { Settings, Pencil, ChevronUp, ChevronDown } from '@lucide/vue'
import { Checkbox } from '@/components/ui/checkbox'
import type { Db_system_config } from '@ws/apisdk/lib/api/globals'
import { MENU_REGISTRY, DEFAULT_GROUP_ORDER } from '~/config/menu-registry'

definePageMeta({ auth: 'authenticated' as const, permissions: ['admin.view'] })
useHead({ title: 'System Configuration' })
const { hasPermission } = usePermissions()
const notify = useNotify()

const configs = ref<Db_system_config[]>([])
const loading = ref(true)

async function fetchConfigs() {
  loading.value = true
  try {
    configs.value = (await Apis.aRootSystemConfig.SystemConfig__list().send()) ?? []
  } catch (err) {
    notify.apiError(err)
  } finally {
    loading.value = false
  }
}

const editOpen = ref(false)
const editKey = ref('')
const editValue = ref('')
const editNote = ref('')
const sidebarHiddenSet = ref(new Set<string>())
const sidebarOrderItems = ref<string[]>([])

function openEdit(cfg: Db_system_config) {
  editKey.value = cfg.config_key!
  editValue.value = cfg.config_value!
  editNote.value = cfg.note ?? ''

  if (cfg.config_key === 'sidebar.hidden') {
    const ids = cfg.config_value
      ? cfg.config_value
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean)
      : []
    sidebarHiddenSet.value = new Set(ids)
  }

  if (cfg.config_key === 'sidebar.order') {
    try {
      sidebarOrderItems.value = cfg.config_value ? (JSON.parse(cfg.config_value) as string[]) : [...DEFAULT_GROUP_ORDER]
    } catch {
      sidebarOrderItems.value = [...DEFAULT_GROUP_ORDER]
    }
  }

  editOpen.value = true
}

async function handleSave() {
  try {
    let value = editValue.value
    if (editKey.value === 'sidebar.hidden') {
      value = [...sidebarHiddenSet.value].join(',')
    }
    if (editKey.value === 'sidebar.order') {
      value = JSON.stringify(sidebarOrderItems.value)
    }
    await Apis.aRootSystemConfig
      .SystemConfig__set({
        data: { key: editKey.value, value, note: editNote.value },
      })
      .send()
    notify.success('Config updated')
    editOpen.value = false
    await fetchConfigs()
  } catch (err) {
    notify.apiError(err)
  }
}

function toggleHidden(id: string, checked: boolean) {
  const s = new Set(sidebarHiddenSet.value)
  if (checked) {
    s.add(id)
  } else {
    s.delete(id)
  }
  sidebarHiddenSet.value = s
}

function moveOrderItem(index: number, direction: -1 | 1) {
  const target = index + direction
  if (target < 0 || target >= sidebarOrderItems.value.length) return
  const arr = [...sidebarOrderItems.value]
  ;[arr[index], arr[target]] = [arr[target]!, arr[index]!]
  sidebarOrderItems.value = arr
}

const menuByGroup = computed(() => {
  const groups = new Map<string, typeof MENU_REGISTRY>()
  for (const item of MENU_REGISTRY) {
    if (!groups.has(item.group)) groups.set(item.group, [])
    groups.get(item.group)!.push(item)
  }
  return [...groups.entries()]
})

onMounted(fetchConfigs)
</script>

<template>
  <div v-if="hasPermission('admin.view')" class="space-y-4">
    <div class="flex items-center gap-2">
      <Settings class="size-5" />
      <h2 class="text-lg font-semibold">System Configuration</h2>
    </div>

    <Card>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Config Key</TableHead>
            <TableHead>Config Value</TableHead>
            <TableHead>Remark</TableHead>
            <TableHead class="w-20">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="cfg in configs" :key="cfg.id">
            <TableCell class="font-mono text-xs">{{ cfg.config_key }}</TableCell>
            <TableCell class="font-mono text-sm">{{ cfg.config_value }}</TableCell>
            <TableCell class="text-xs text-muted-foreground">{{ cfg.note || '-' }}</TableCell>
            <TableCell>
              <Button variant="ghost" size="sm" @click="openEdit(cfg)"> <Pencil class="size-3.5" /> Edit </Button>
            </TableCell>
          </TableRow>
          <TableSkeleton v-if="loading" :colspan="4" :rows="3" />
          <TableRow v-if="!loading && configs.length === 0">
            <TableCell colspan="4" class="text-center text-muted-foreground">No configs</TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </Card>

    <Dialog v-model:open="editOpen">
      <DialogContent :class="editKey === 'allocation.auto_status' ? 'max-w-sm' : 'max-w-md'">
        <DialogHeader><DialogTitle>Edit Config</DialogTitle></DialogHeader>
        <div class="space-y-3">
          <div class="space-y-1.5">
            <Label for="config-key">Config Key</Label>
            <Input id="config-key" :value="editKey" disabled class="text-muted-foreground" />
          </div>
          <div class="space-y-1.5">
            <Label for="config-value">Config Value</Label>

            <template v-if="editKey === 'allocation.auto_status'">
              <Select v-model="editValue">
                <SelectTrigger><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="completed">completed — Auto Complete</SelectItem>
                  <SelectItem value="pending_approval">pending_approval — Pending Approval</SelectItem>
                </SelectContent>
              </Select>
            </template>

            <template v-else-if="editKey === 'sidebar.hidden'">
              <div class="space-y-3 max-h-72 overflow-y-auto rounded-md border p-3">
                <div v-for="[group, items] in menuByGroup" :key="group" class="space-y-1">
                  <p class="text-xs font-semibold text-muted-foreground">
                    {{ group }}
                  </p>
                  <div class="space-y-0.5 pl-1">
                    <label
                      v-for="item in items"
                      :key="item.id"
                      class="flex cursor-pointer items-center gap-2 rounded px-1 py-0.5 text-sm hover:bg-muted"
                    >
                      <Checkbox
                        :model-value="sidebarHiddenSet.has(item.id)"
                        @update:model-value="toggleHidden(item.id, $event as boolean)"
                      />
                      <span>{{ item.label }}</span>
                    </label>
                  </div>
                </div>
              </div>
              <p class="text-xs text-muted-foreground">Checked menu items will be hidden in the sidebar</p>
            </template>

            <template v-else-if="editKey === 'sidebar.order'">
              <div class="space-y-1 rounded-md border p-0.5">
                <div
                  v-for="(label, i) in sidebarOrderItems"
                  :key="label"
                  class="flex items-center justify-between gap-2 rounded px-2 py-1.5 hover:bg-muted/50"
                >
                  <span class="text-sm">{{ label }}</span>
                  <div class="flex gap-0.5">
                    <Button
                      variant="ghost"
                      size="icon"
                      class="size-7"
                      :disabled="i === 0"
                      aria-label="Move up"
                      @click="moveOrderItem(i, -1)"
                    >
                      <ChevronUp class="size-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      class="size-7"
                      :disabled="i === sidebarOrderItems.length - 1"
                      aria-label="Move down"
                      @click="moveOrderItem(i, 1)"
                    >
                      <ChevronDown class="size-3.5" />
                    </Button>
                  </div>
                </div>
              </div>
              <p class="text-xs text-muted-foreground">Drag to reorder the sidebar groups</p>
            </template>

            <Input v-else v-model="editValue" />
          </div>
          <div class="space-y-1.5">
            <Label for="config-note">Remark</Label>
            <Input id="config-note" v-model="editNote" placeholder="Optional" />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" @click="editOpen = false">Cancel</Button>
          <Button @click="handleSave">Save</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
</template>
