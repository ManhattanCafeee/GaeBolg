<script setup lang="ts">
import { Plus } from '@lucide/vue'
import type { Root_role_out, Root_role_in } from '@ws/apisdk/lib/api/globals'

definePageMeta({ auth: 'authenticated' as const, permissions: ['role.view'] })
useHead({ title: 'Role Management' })

const notify = useNotify()
const { hasPermission } = usePermissions()

const { data: roles, loading, send: refresh } = useRequest(() => Apis.aRootRole.Role__list())

const sortedRoles = computed(() => {
  if (!roles.value) return []
  return [...roles.value].sort((a, b) => {
    if (a.is_system === b.is_system) return 0
    return a.is_system ? -1 : 1
  })
})

const dialogOpen = ref(false)
const detailOpen = ref(false)
const editingRole = ref<Root_role_out | null>(null)
const viewingRole = ref<Root_role_out | null>(null)
const deletingRole = ref<Root_role_out | null>(null)
const deleteOpen = ref(false)
const deleting = ref(false)
const fetching = ref(false)

function openCreate() {
  editingRole.value = null
  dialogOpen.value = true
}

function openDetail(role: Root_role_out) {
  viewingRole.value = role
  detailOpen.value = true
}

async function openEdit(role: Root_role_out) {
  detailOpen.value = false
  fetching.value = true
  try {
    const res = await Apis.aRootRole
      .Role__get({
        pathParams: { id: role.id },
      })
      .send()
    editingRole.value = res as Root_role_out
    dialogOpen.value = true
  } catch (err) {
    notify.apiError(err)
  } finally {
    fetching.value = false
  }
}

function openDelete(role: Root_role_out) {
  deletingRole.value = role
  deleteOpen.value = true
}

async function handleSave(data: Root_role_in) {
  try {
    if (editingRole.value) {
      await Apis.aRootRole
        .Role__update({
          pathParams: { id: editingRole.value.id },
          data,
        })
        .send()
      notify.success('Role updated')
    } else {
      await Apis.aRootRole.Role__create({ data }).send()
      notify.success('Role created')
    }
    dialogOpen.value = false
    refresh()
  } catch (err) {
    notify.apiError(err)
  }
}

async function handleDelete() {
  if (!deletingRole.value) return
  deleting.value = true
  try {
    await Apis.aRootRole.Role__remove({ pathParams: { id: deletingRole.value.id } }).send()
    notify.success('Role deleted')
    deleteOpen.value = false
    deletingRole.value = null
    refresh()
  } catch (err) {
    notify.apiError(err)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div>
    <div class="mb-4 flex items-center justify-between">
      <p class="text-sm text-muted-foreground">{{ sortedRoles?.length ?? 0 }} records in total</p>
      <Button v-if="hasPermission('role.create')" :disabled="fetching" @click="openCreate">
        <Plus class="mr-1 size-4" /> Create Role
      </Button>
    </div>

    <Card>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>ID</TableHead>
            <TableHead>Name</TableHead>
            <TableHead>Slug</TableHead>
            <TableHead>Description</TableHead>
            <TableHead>System Role</TableHead>
            <TableHead>Permissions</TableHead>
            <TableHead class="text-right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="role in sortedRoles" :key="role.id" class="cursor-pointer" @click="openDetail(role)">
            <TableCell class="font-mono text-xs">{{ role.id }}</TableCell>
            <TableCell class="font-medium">{{ role.name }}</TableCell>
            <TableCell class="font-mono text-xs">{{ role.slug }}</TableCell>
            <TableCell class="text-xs text-muted-foreground">{{ role.description }}</TableCell>
            <TableCell>
              <Badge v-if="role.is_system" variant="secondary">System</Badge>
            </TableCell>
            <TableCell>
              <div class="flex flex-wrap gap-1">
                <Badge v-for="p in role.permissions" :key="p.slug" variant="outline" class="text-xs">
                  {{ p.name }}
                </Badge>
              </div>
            </TableCell>
            <TableCell class="text-right" @click.stop>
              <Button variant="ghost" size="sm" :disabled="role.is_system || fetching" @click="openEdit(role)"
                >Edit</Button
              >
              <Button
                variant="ghost"
                size="sm"
                class="text-destructive"
                :disabled="role.is_system"
                @click="openDelete(role)"
              >
                Delete
              </Button>
            </TableCell>
          </TableRow>
          <TableSkeleton v-if="loading" :colspan="7" />
          <TableRow v-if="!loading && (!sortedRoles || sortedRoles.length === 0)">
            <TableCell colspan="7" class="text-center text-muted-foreground">No data</TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </Card>

    <RoleDetailSheet v-model:open="detailOpen" :role="viewingRole" @edit="openEdit" />
    <RoleDialog v-model:open="dialogOpen" :role="editingRole" @save="handleSave" />
    <ConfirmDelete v-model:open="deleteOpen" :loading="deleting" @confirm="handleDelete" />
  </div>
</template>
