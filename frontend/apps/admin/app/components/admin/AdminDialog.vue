<script setup lang="ts">
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'
import type { Root_admin_out, Root_admin_in, Root_store_out, Db_sys_user_status } from '@ws/apisdk/lib/api/globals'

const props = withDefaults(
  defineProps<{
    admin?: Root_admin_out | null
  }>(),
  {
    admin: null,
  },
)

const open = defineModel<boolean>('open')
const emit = defineEmits<{ save: [data: Root_admin_in] }>()

const isEdit = computed(() => !!props.admin)

const username = ref('')
const password = ref('')
const name_ = ref('')
const phone = ref('')
const status_ = ref<Db_sys_user_status>('normal')
const storeIds = ref<number[]>([])
const remark = ref('')
const selectedRoleIds = ref<number[]>([])
const wxOpenid = ref('')

const { data: allRoles } = useRequest(() => Apis.aRootRole.Role__list())
const { data: allStores } = useRequest(() => Apis.aRootStore.Store__list())

function resetForm() {
  username.value = props.admin?.username ?? ''
  password.value = ''
  name_.value = props.admin?.name ?? ''
  phone.value = props.admin?.phone ?? ''
  status_.value = props.admin?.status ?? 'normal'
  storeIds.value = props.admin?.store_ids ?? []
  wxOpenid.value = props.admin?.wx_openid ?? ''
  remark.value = props.admin?.remark ?? ''
  selectedRoleIds.value = props.admin?.roles?.map((r: { id: number }) => r.id) ?? []
}

watch(open, (v) => {
  if (v) resetForm()
})

function toggleStore(storeId: number) {
  const idx = storeIds.value.indexOf(storeId)
  if (idx >= 0) {
    storeIds.value.splice(idx, 1)
  } else {
    storeIds.value.push(storeId)
  }
}

function toggleRole(roleId: number) {
  const idx = selectedRoleIds.value.indexOf(roleId)
  if (idx >= 0) {
    selectedRoleIds.value.splice(idx, 1)
  } else {
    selectedRoleIds.value.push(roleId)
  }
}

function handleSave() {
  const data: Root_admin_in = {
    username: username.value,
    name: name_.value,
    phone: phone.value,
    status: status_.value,
    store_ids: storeIds.value,
    remark: remark.value,
    wx_openid: wxOpenid.value || undefined,
  }
  if (password.value) {
    data.password = password.value
  }
  if (selectedRoleIds.value.length > 0) {
    data.roles = selectedRoleIds.value
  }
  emit('save', data)
}
</script>

<template>
  <Dialog :open="open" @update:open="open = $event">
    <DialogContent class="sm:max-w-sm">
      <DialogHeader>
        <DialogTitle>{{ isEdit ? 'Edit User' : 'Create User' }}</DialogTitle>
        <DialogDescription>
          {{ isEdit ? 'Edit user info and roles' : 'Create a new system user' }}
        </DialogDescription>
      </DialogHeader>
      <div class="space-y-4">
        <div class="space-y-2">
          <Label for="admin-username">Username <span class="text-destructive">*</span></Label>
          <Input id="admin-username" v-model="username" placeholder="4-20 characters" />
        </div>
        <div class="space-y-2">
          <Label for="admin-password"> Password <span v-if="!isEdit" class="text-destructive">*</span> </Label>
          <Input
            id="admin-password"
            v-model="password"
            type="password"
            :placeholder="isEdit ? 'Leave blank to keep the current password' : '4-20 characters'"
          />
        </div>
        <div class="space-y-2">
          <Label for="admin-name">Name</Label>
          <Input id="admin-name" v-model="name_" placeholder="Display name" />
        </div>
        <div class="space-y-2">
          <Label for="admin-phone">Phone</Label>
          <Input id="admin-phone" v-model="phone" placeholder="Contact phone" />
        </div>
        <div class="space-y-2">
          <Label for="admin-wxopenid">WeChat OpenID</Label>
          <Input id="admin-wxopenid" v-model="wxOpenid" placeholder="WeChat user identifier" />
        </div>
        <div class="space-y-2">
          <Label for="admin-status">Status</Label>
          <Select v-model="status_">
            <SelectTrigger id="admin-status" class="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="normal">Active</SelectItem>
              <SelectItem value="disabled">Disabled</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="space-y-2">
          <Label>Store</Label>
          <div class="max-h-40 space-y-1 overflow-y-auto rounded-md border p-2">
            <label
              v-for="s in (allStores as Root_store_out[]) ?? []"
              :key="s.id"
              class="flex items-center gap-2 cursor-pointer"
              @click.prevent="toggleStore(s.id!)"
            >
              <Checkbox :model-value="storeIds.includes(s.id!)" />
              <span class="text-sm leading-none">{{ s.name }}</span>
            </label>
            <p v-if="!allStores?.length" class="text-xs text-muted-foreground">No stores yet</p>
          </div>
        </div>
        <div class="space-y-2">
          <Label for="admin-remark">Remark</Label>
          <Input id="admin-remark" v-model="remark" placeholder="Remark" />
        </div>
        <div class="space-y-2">
          <Label>Role</Label>
          <div class="max-h-40 space-y-1 overflow-y-auto rounded-md border p-2">
            <label
              v-for="r in allRoles"
              :key="r.id"
              class="flex items-center gap-2 cursor-pointer"
              @click.prevent="toggleRole(r.id!)"
            >
              <Checkbox :model-value="selectedRoleIds.includes(r.id!)" />
              <span class="text-sm leading-none">{{ r.name }}</span>
              <span class="text-xs text-muted-foreground">({{ r.slug }})</span>
            </label>
            <p v-if="!allRoles?.length" class="text-xs text-muted-foreground">No roles yet</p>
          </div>
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" @click="open = false">Cancel</Button>
        <Button variant="outline" @click="resetForm">Reset</Button>
        <Button :disabled="!username || (!isEdit && !password)" @click="handleSave">{{
          isEdit ? 'Save' : 'Create'
        }}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
