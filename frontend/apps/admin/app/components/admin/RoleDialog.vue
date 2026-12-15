<script setup lang="ts">
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'
import type { Root_role_out, Root_permission_out, Root_role_in } from '@ws/apisdk/lib/api/globals'
import { PERM_GROUP_LABELS } from '~/config/perm-labels'

const props = withDefaults(
  defineProps<{
    role?: Root_role_out | null
  }>(),
  {
    role: null,
  },
)

const open = defineModel<boolean>('open')
const emit = defineEmits<{ save: [data: Root_role_in] }>()

function groupLabel(group: string): string {
  return PERM_GROUP_LABELS[group] || group
}

const isEdit = computed(() => !!props.role)

const name = ref('')
const slug = ref('')
const description = ref('')
const selectedPermIds = ref<number[]>([])

const { data: allPermissions } = useRequest(() => Apis.aRootRole.Permission__list())

const permissionGroups = computed(() => {
  const groups = new Map<string, Root_permission_out[]>()
  for (const p of allPermissions.value ?? []) {
    const g = p.group || 'Other'
    if (!groups.has(g)) groups.set(g, [])
    groups.get(g)!.push(p)
  }
  return Array.from(groups.entries()).map(([group, perms]) => {
    const ids = perms.map((p) => p.id!)
    const selected = ids.filter((id: number) => selectedPermIds.value.includes(id))
    return {
      group,
      perms,
      allSelected: selected.length === ids.length,
      someSelected: selected.length > 0 && selected.length < ids.length,
      ids,
    }
  })
})

function toggleGroup(ids: number[]) {
  const allSelected = ids.every((id) => selectedPermIds.value.includes(id))
  if (allSelected) {
    selectedPermIds.value = selectedPermIds.value.filter((id) => !ids.includes(id))
  } else {
    for (const id of ids) {
      if (!selectedPermIds.value.includes(id)) {
        selectedPermIds.value.push(id)
      }
    }
  }
}

function resetForm() {
  name.value = props.role?.name ?? ''
  slug.value = props.role?.slug ?? ''
  description.value = props.role?.description ?? ''
  selectedPermIds.value = props.role?.permissions?.map((p) => p.id) ?? []
}

watch(open, (v) => {
  if (v) resetForm()
})

function togglePermission(permId: number) {
  const idx = selectedPermIds.value.indexOf(permId)
  if (idx >= 0) {
    selectedPermIds.value.splice(idx, 1)
  } else {
    selectedPermIds.value.push(permId)
  }
}

function handleSave() {
  const data: Root_role_in = {
    name: name.value,
    slug: slug.value,
    description: description.value,
    permissions: selectedPermIds.value,
  }
  emit('save', data)
}
</script>

<template>
  <Dialog :open="open" @update:open="open = $event">
    <DialogContent class="sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{{ isEdit ? 'Edit Role' : 'Create Role' }}</DialogTitle>
        <DialogDescription>
          {{ isEdit ? 'Edit role info and permissions' : 'Create a new role and assign permissions' }}
        </DialogDescription>
      </DialogHeader>
      <div class="space-y-4">
        <div class="space-y-2">
          <Label for="role-name">Name <span class="text-destructive">*</span></Label>
          <Input id="role-name" v-model="name" placeholder="Role name" />
        </div>
        <div class="space-y-2">
          <Label for="role-slug">Slug <span class="text-destructive">*</span></Label>
          <Input id="role-slug" v-model="slug" placeholder="Role slug" :disabled="isEdit && role?.is_system" />
        </div>
        <div class="space-y-2">
          <Label for="role-desc">Description</Label>
          <Input id="role-desc" v-model="description" placeholder="Role description" />
        </div>
        <div class="space-y-2">
          <Label>Permissions</Label>
          <div class="max-h-72 space-y-3 overflow-y-auto rounded-md border p-3">
            <div v-for="g in permissionGroups" :key="g.group">
              <label class="mb-1 flex items-center gap-2 cursor-pointer" @click.prevent="toggleGroup(g.ids)">
                <Checkbox :model-value="g.allSelected ? true : g.someSelected ? 'indeterminate' : false" />
                <span class="text-xs font-medium text-muted-foreground">{{ groupLabel(g.group) }}</span>
              </label>
              <div class="ml-5 space-y-1">
                <label
                  v-for="p in g.perms"
                  :key="p.id"
                  class="flex items-center gap-2 cursor-pointer"
                  @click.prevent="togglePermission(p.id!)"
                >
                  <Checkbox :model-value="selectedPermIds.includes(p.id!)" />
                  <span class="text-sm leading-none">{{ p.name }}</span>
                  <span class="text-xs text-muted-foreground">({{ p.slug }})</span>
                </label>
              </div>
            </div>
          </div>
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" @click="open = false">Cancel</Button>
        <Button variant="outline" @click="resetForm">Reset</Button>
        <Button :disabled="!name || !slug" @click="handleSave">
          {{ isEdit ? 'Save' : 'Create' }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
