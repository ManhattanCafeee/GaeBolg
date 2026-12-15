<script setup lang="ts">
import { MENU_REGISTRY } from '~/config/menu-registry'
import { useDashboardShortcuts } from '~/composables/useDashboardShortcuts'

const open = defineModel<boolean>('open', { required: true })

const { activeIds, setActiveIds, resetDefaults } = useDashboardShortcuts()
const { hasPermission } = usePermissions()

const selectedIds = ref<string[]>([...activeIds.value])

function isSelected(id: string) {
  return selectedIds.value.includes(id)
}

function canSelect(shortcut: { perm?: string }) {
  return !shortcut.perm || hasPermission(shortcut.perm)
}

function toggle(id: string, checked: boolean) {
  if (checked) {
    if (!selectedIds.value.includes(id)) {
      selectedIds.value = [...selectedIds.value, id]
    }
  } else {
    selectedIds.value = selectedIds.value.filter((i) => i !== id)
  }
}

function handleSave() {
  setActiveIds(selectedIds.value)
  open.value = false
}

function handleReset() {
  resetDefaults()
  selectedIds.value = [...activeIds.value]
}

watch(open, (v) => {
  if (v) selectedIds.value = [...activeIds.value]
})
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>Edit shortcuts</DialogTitle>
        <DialogDescription>Choose which shortcuts appear on the dashboard</DialogDescription>
      </DialogHeader>
      <div class="max-h-80 space-y-2 overflow-y-auto">
        <div
          v-for="s in MENU_REGISTRY"
          :key="s.id"
          class="flex items-center gap-3 rounded-lg border p-3"
          :class="canSelect(s) ? '' : 'opacity-50'"
        >
          <Checkbox
            :model-value="isSelected(s.id)"
            :disabled="!canSelect(s)"
            @update:model-value="toggle(s.id, $event as boolean)"
          />
          <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted">
            <component :is="s.icon" class="size-4" />
          </div>
          <div class="min-w-0 flex-1">
            <p class="text-sm font-medium">{{ s.label }}</p>
            <p class="text-xs text-muted-foreground">{{ s.desc }}</p>
          </div>
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" @click="handleReset">Restore defaults</Button>
        <Button @click="handleSave">Save</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
