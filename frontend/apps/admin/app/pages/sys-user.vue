<script setup lang="ts">
import { Plus } from '@lucide/vue'
import type { Root_admin_out, Root_admin_in } from '@ws/apisdk/lib/api/globals'
import { formatDateTime } from '@ws/apisdk/utils/format'

definePageMeta({ auth: 'authenticated' as const, permissions: ['admin.view'] })
useHead({ title: 'User Management' })

const notify = useNotify()
const { hasPermission } = usePermissions()

const page = ref(1)
const size = 20

const {
  data: resp,
  loading,
  send: refresh,
} = useRequest(() => Apis.aRootAdmin.Admin__list({ params: { page: page.value, size } }))

const items = computed(() => extractData(resp.value) as Root_admin_out[])
const total = computed(() => extractTotal(resp.value))

const dialogOpen = ref(false)
const detailOpen = ref(false)
const editingAdmin = ref<Root_admin_out | null>(null)
const viewingAdmin = ref<Root_admin_out | null>(null)
const deletingAdmin = ref<Root_admin_out | null>(null)
const deleteOpen = ref(false)
const deleting = ref(false)

function onPageChange(p: number) {
  page.value = p
  refresh()
}

async function handleSave(data: Root_admin_in) {
  try {
    if (editingAdmin.value) {
      await Apis.aRootAdmin.Admin__update({ pathParams: { id: editingAdmin.value.id }, data }).send()
      notify.success('User updated')
    } else {
      await Apis.aRootAdmin.Admin__create({ data }).send()
      notify.success('User created')
    }
    dialogOpen.value = false
    refresh()
  } catch (err) {
    notify.apiError(err)
  }
}

async function handleDelete() {
  if (!deletingAdmin.value) return
  deleting.value = true
  try {
    await Apis.aRootAdmin.Admin__remove({ pathParams: { id: deletingAdmin.value.id } }).send()
    notify.success('User deleted')
    deleteOpen.value = false
    deletingAdmin.value = null
    refresh()
  } catch (err) {
    notify.apiError(err)
  } finally {
    deleting.value = false
  }
}

function openCreate() {
  editingAdmin.value = null
  dialogOpen.value = true
}

function openDetail(admin: Root_admin_out) {
  viewingAdmin.value = admin
  detailOpen.value = true
}

function openEdit(admin: Root_admin_out) {
  detailOpen.value = false
  editingAdmin.value = admin
  dialogOpen.value = true
}

function openDelete(admin: Root_admin_out) {
  deletingAdmin.value = admin
  deleteOpen.value = true
}
</script>

<template>
  <div>
    <div class="mb-4 flex items-center justify-between">
      <p class="text-sm text-muted-foreground">{{ total }} records in total</p>
      <Button @click="openCreate"> <Plus class="mr-1 size-4" /> Create User </Button>
    </div>

    <Card>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>ID</TableHead>
            <TableHead>Username</TableHead>
            <TableHead>Name</TableHead>
            <TableHead>OpenID</TableHead>
            <TableHead>Status</TableHead>
            <TableHead v-if="hasPermission('admin.role.view')">Role</TableHead>
            <TableHead>Created At</TableHead>
            <TableHead class="text-right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="admin in items" :key="admin.id" class="cursor-pointer" @click="openDetail(admin)">
            <TableCell class="font-mono text-xs">{{ admin.id }}</TableCell>
            <TableCell class="font-medium">{{ admin.username }}</TableCell>
            <TableCell class="text-xs">{{ admin.name || '-' }}</TableCell>
            <TableCell class="font-mono text-xs max-w-[120px] truncate" :title="admin.wx_openid">{{
              admin.wx_openid || '-'
            }}</TableCell>
            <TableCell>
              <Badge :variant="admin.status === 'disabled' ? 'destructive' : 'default'" class="text-xs">
                {{ admin.status === 'disabled' ? 'Disabled' : 'Active' }}
              </Badge>
            </TableCell>
            <TableCell v-if="hasPermission('admin.role.view')">
              <div class="flex flex-wrap gap-1">
                <Badge v-for="r in admin.roles" :key="r.id" variant="outline" class="text-xs">
                  {{ r.name }}
                </Badge>
                <span v-if="!admin.roles?.length" class="text-xs text-muted-foreground">-</span>
              </div>
            </TableCell>
            <TableCell class="text-xs text-muted-foreground">{{ formatDateTime(admin.created_at) }}</TableCell>
            <TableCell class="text-right" @click.stop>
              <Button variant="ghost" size="sm" @click="openEdit(admin)">Edit</Button>
              <Button variant="ghost" size="sm" class="text-destructive" @click="openDelete(admin)">Delete</Button>
            </TableCell>
          </TableRow>
          <TableSkeleton v-if="loading" :colspan="hasPermission('admin.role.view') ? 8 : 7" />
          <TableRow v-if="!loading && items.length === 0">
            <TableCell :colspan="hasPermission('admin.role.view') ? 8 : 7" class="text-center text-muted-foreground"
              >No data</TableCell
            >
          </TableRow>
        </TableBody>
      </Table>
    </Card>

    <AppPagination :total="total" :page="page" :size="size" @change="onPageChange" />
    <AdminDetailSheet v-model:open="detailOpen" :admin="viewingAdmin" @edit="openEdit" />
    <AdminDialog v-model:open="dialogOpen" :admin="editingAdmin" @save="handleSave" />
    <ConfirmDelete v-model:open="deleteOpen" :loading="deleting" @confirm="handleDelete" />
  </div>
</template>
