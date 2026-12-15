<script setup lang="ts">
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'
import type { Root_store_out, Root_store_in, Db_store_status } from '@ws/apisdk/lib/api/globals'

const props = withDefaults(
  defineProps<{
    store?: Root_store_out | null
  }>(),
  {
    store: null,
  },
)

const open = defineModel<boolean>('open')
const emit = defineEmits<{ save: [data: Root_store_in] }>()

const isEdit = computed(() => !!props.store)

const name = ref('')
const code = ref('')
const address = ref('')
const phone = ref('')
const status = ref<Db_store_status>('normal')

function resetForm() {
  name.value = props.store?.name ?? ''
  code.value = props.store?.code ?? ''
  address.value = props.store?.address ?? ''
  phone.value = props.store?.phone ?? ''
  status.value = props.store?.status ?? 'normal'
}

watch(open, (v) => {
  if (v) resetForm()
})

function handleSave() {
  emit('save', {
    name: name.value,
    code: code.value,
    address: address.value || undefined,
    phone: phone.value || undefined,
    status: status.value,
  })
}
</script>

<template>
  <Dialog :open="open" @update:open="open = $event">
    <DialogContent class="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>{{ isEdit ? 'Edit Store' : 'Create Store' }}</DialogTitle>
        <DialogDescription>{{
          isEdit ? 'Edit store info' : 'Fill in store info to create a new store'
        }}</DialogDescription>
      </DialogHeader>
      <div class="space-y-4">
        <div class="space-y-2">
          <Label for="store-name">Store Name <span class="text-destructive">*</span></Label>
          <Input id="store-name" v-model="name" placeholder="Enter store name" />
        </div>
        <div class="space-y-2">
          <Label for="store-code">Store Code <span class="text-destructive">*</span></Label>
          <Input id="store-code" v-model="code" placeholder="Enter store code (unique)" />
        </div>
        <div class="space-y-2">
          <Label for="store-address">Address</Label>
          <Input id="store-address" v-model="address" placeholder="Enter address" />
        </div>
        <div class="space-y-2">
          <Label for="store-phone">Phone</Label>
          <Input id="store-phone" v-model="phone" placeholder="Enter phone" />
        </div>
        <div class="space-y-2">
          <Label for="store-status">Status <span class="text-destructive">*</span></Label>
          <Select v-model="status">
            <SelectTrigger id="store-status" class="w-full">
              <SelectValue placeholder="Select status" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="normal">Active</SelectItem>
              <SelectItem value="disable">Suspended</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" @click="open = false">Cancel</Button>
        <Button variant="outline" @click="resetForm">Reset</Button>
        <Button @click="handleSave">{{ isEdit ? 'Save' : 'Create' }}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
