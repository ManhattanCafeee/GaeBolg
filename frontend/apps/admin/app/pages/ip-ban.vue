<script setup lang="ts">
import { Ban } from '@lucide/vue'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
  AlertDialogAction,
} from '@/components/ui/alert-dialog'
import type { Root_ip_ban_out, IpBanIn } from '@ws/apisdk/lib/api/globals'
import { formatDateTime } from '@ws/apisdk/utils/format'

definePageMeta({ auth: 'authenticated' as const, permissions: ['ipban.view'] })
useHead({ title: 'IP Ban' })

const notify = useNotify()
const { hasPermission } = usePermissions()

const page = ref(1)
const size = 20

const {
  data: resp,
  loading,
  send: refresh,
} = useRequest(() => Apis.aRootIpban.IpBan__list({ params: { page: page.value, size } }))

const items = computed(() => extractData(resp.value) as Root_ip_ban_out[])
const total = computed(() => extractTotal(resp.value))

const dialogOpen = ref(false)
const unbanning = ref<Root_ip_ban_out | null>(null)
const unbanOpen = ref(false)
const unbanLoading = ref(false)

function onPageChange(p: number) {
  page.value = p
  refresh()
}

async function handleSave(data: IpBanIn) {
  try {
    await Apis.aRootIpban.IpBan__create({ data }).send()
    notify.success('IP banned')
    dialogOpen.value = false
    refresh()
  } catch (err) {
    notify.apiError(err)
  }
}

function openUnban(item: Root_ip_ban_out) {
  unbanning.value = item
  unbanOpen.value = true
}

async function handleUnban() {
  if (!unbanning.value) return
  unbanLoading.value = true
  try {
    await Apis.aRootIpban.IpBan__unban({ data: { ip: unbanning.value.ip } }).send()
    notify.success('Unbanned')
    unbanOpen.value = false
    unbanning.value = null
    refresh()
  } catch (err) {
    notify.apiError(err)
  } finally {
    unbanLoading.value = false
  }
}
</script>

<template>
  <div>
    <div class="mb-4 flex items-center justify-between">
      <p class="text-sm text-muted-foreground">{{ total }} records in total</p>
      <Button v-if="hasPermission('ipban.manage')" @click="dialogOpen = true">
        <Ban class="mr-1 size-4" /> Ban IP
      </Button>
    </div>

    <Card>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>IP Address</TableHead>
            <TableHead>Ban Reason</TableHead>
            <TableHead>Banned Until</TableHead>
            <TableHead>Operator</TableHead>
            <TableHead>Banned At</TableHead>
            <TableHead class="text-right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="ban in items" :key="ban.id">
            <TableCell class="font-mono text-xs">{{ ban.ip }}</TableCell>
            <TableCell class="text-xs">{{ ban.reason || '-' }}</TableCell>
            <TableCell class="text-xs">
              <Badge :variant="ban.expires_at ? 'outline' : 'destructive'" class="text-xs">
                {{ ban.expires_at ? formatDateTime(ban.expires_at) : 'Permanent' }}
              </Badge>
            </TableCell>
            <TableCell class="text-xs">
              <Badge v-if="ban.created_by === 0" variant="secondary">System</Badge>
              <span v-else class="font-mono text-xs">{{ ban.created_by_name || ban.created_by }}</span>
            </TableCell>
            <TableCell class="text-xs text-muted-foreground">{{ formatDateTime(ban.created_at) }}</TableCell>
            <TableCell class="text-right">
              <Button
                v-if="hasPermission('ipban.manage')"
                variant="ghost"
                size="sm"
                class="text-destructive"
                @click="openUnban(ban)"
                >Unban</Button
              >
            </TableCell>
          </TableRow>
          <TableSkeleton v-if="loading" :colspan="6" />
          <TableRow v-if="!loading && items.length === 0">
            <TableCell colspan="6" class="text-center text-muted-foreground">No data</TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </Card>

    <AppPagination :total="total" :page="page" :size="size" @change="onPageChange" />
    <IpBanDialog v-model:open="dialogOpen" @save="handleSave" />
    <AlertDialog :open="unbanOpen" @update:open="unbanOpen = $event">
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Unban {{ unbanning?.ip }}</AlertDialogTitle>
          <AlertDialogDescription>After unbanning, this IP can sign in to the system again.</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction :disabled="unbanLoading" @click="handleUnban">
            {{ unbanLoading ? 'Unbanning...' : 'Confirm Unban' }}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </div>
</template>
