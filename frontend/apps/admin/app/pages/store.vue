<script setup lang="ts">
import { Plus } from '@lucide/vue'
import type { Root_store_out, Root_store_in } from '@ws/apisdk/lib/api/globals'

definePageMeta({ auth: 'authenticated' as const, permissions: ['store.view'] })
useHead({ title: 'Store Management' })

const notify = useNotify()

const stores = ref<Root_store_out[]>([])
const loading = ref(true)
const dialogOpen = ref(false)
const editingStore = ref<Root_store_out | null>(null)
const deletingStore = ref<Root_store_out | null>(null)
const deleteOpen = ref(false)
const deleting = ref(false)

async function fetchStores() {
  loading.value = true
  try {
    stores.value = (await Apis.aRootStore.Store__list().send()) ?? []
  } catch (err) {
    notify.apiError(err, 'Failed to fetch store list')
  } finally {
    loading.value = false
  }
}

async function handleSave(data: Root_store_in) {
  try {
    if (editingStore.value) {
      await Apis.aRootStore.Store__update({ pathParams: { id: editingStore.value.id }, data }).send()
      notify.success('Store updated')
    } else {
      await Apis.aRootStore.Store__create({ data }).send()
      notify.success('Store created')
    }
    dialogOpen.value = false
    await fetchStores()
  } catch (err) {
    notify.apiError(err)
  }
}

async function handleDelete() {
  if (!deletingStore.value) return
  deleting.value = true
  try {
    await Apis.aRootStore.Store__remove({ pathParams: { id: deletingStore.value.id } }).send()
    notify.success('Store deleted')
    deleteOpen.value = false
    deletingStore.value = null
    await fetchStores()
  } catch (err) {
    notify.apiError(err)
  } finally {
    deleting.value = false
  }
}

async function toggleStatus(store: Root_store_out) {
  const newStatus = store.status === 'normal' ? 'disable' : 'normal'
  try {
    await Apis.aRootStore
      .Store__toggleStatus({
        pathParams: { id: store.id },
        data: { status: newStatus },
      })
      .send()
    store.status = newStatus
    notify.success(newStatus === 'normal' ? 'Store enabled' : 'Store suspended')
  } catch (err) {
    notify.apiError(err)
  }
}

function openCreate() {
  editingStore.value = null
  dialogOpen.value = true
}

function openEdit(store: Root_store_out) {
  editingStore.value = store
  dialogOpen.value = true
}

function openDelete(store: Root_store_out) {
  deletingStore.value = store
  deleteOpen.value = true
}

onMounted(fetchStores)
</script>

<template>
  <div>
    <div class="mb-4 flex items-center justify-between">
      <p class="text-sm text-muted-foreground">{{ stores.length }} records in total</p>
      <Button @click="openCreate"> <Plus class="mr-1 size-4" /> Create Store </Button>
    </div>

    <Card>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>ID</TableHead>
            <TableHead>Store Name</TableHead>
            <TableHead>Code</TableHead>
            <TableHead>Address</TableHead>
            <TableHead>Phone</TableHead>
            <TableHead>Status</TableHead>
            <TableHead class="text-right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="store in stores" :key="store.id">
            <TableCell class="font-mono text-xs">{{ store.id }}</TableCell>
            <TableCell class="font-medium">{{ store.name }}</TableCell>
            <TableCell class="font-mono text-xs">{{ store.code }}</TableCell>
            <TableCell class="max-w-[200px] truncate text-muted-foreground">{{ store.address || '-' }}</TableCell>
            <TableCell>{{ store.phone || '-' }}</TableCell>
            <TableCell>
              <Badge
                :variant="store.status === 'normal' ? 'default' : 'secondary'"
                class="cursor-pointer"
                @click="toggleStatus(store)"
              >
                {{ store.status === 'normal' ? 'Active' : 'Suspended' }}
              </Badge>
            </TableCell>
            <TableCell class="text-right">
              <Button variant="ghost" size="sm" @click="openEdit(store)">Edit</Button>
              <Button variant="ghost" size="sm" class="text-destructive" @click="openDelete(store)">Delete</Button>
            </TableCell>
          </TableRow>
          <TableSkeleton v-if="loading" :colspan="7" />
          <TableRow v-if="!loading && stores.length === 0">
            <TableCell colspan="7" class="text-center text-muted-foreground">No data</TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </Card>

    <StoreDialog v-model:open="dialogOpen" :store="editingStore" @save="handleSave" />
    <ConfirmDelete v-model:open="deleteOpen" :loading="deleting" @confirm="handleDelete" />
  </div>
</template>
