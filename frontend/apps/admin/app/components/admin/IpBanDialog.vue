<script setup lang="ts">
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'
import { DatePicker } from '@/components/ui/date-picker'
import { getLocalTimeZone, today } from '@internationalized/date'
import type { DateValue } from 'reka-ui'
import type { IpBanIn } from '@ws/apisdk/lib/api/globals'

const open = defineModel<boolean>('open')
const emit = defineEmits<{ save: [data: IpBanIn] }>()

const ip = ref('')
const reason = ref('')
const expiresDate = ref<DateValue>()
const expiresHour = ref('00')
const expiresMinute = ref('00')

const hours = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, '0'))
const minutes = Array.from({ length: 60 }, (_, i) => String(i).padStart(2, '0'))

function resetForm() {
  ip.value = ''
  reason.value = ''
  expiresDate.value = undefined
  expiresHour.value = '00'
  expiresMinute.value = '00'
}

watch(open, (v) => {
  if (v) resetForm()
})

function handleSave() {
  const data: IpBanIn = { ip: ip.value.trim() }
  if (reason.value.trim()) data.reason = reason.value.trim()
  if (expiresDate.value) {
    const d = new Date(
      expiresDate.value.year,
      expiresDate.value.month - 1,
      expiresDate.value.day,
      Number(expiresHour.value),
      Number(expiresMinute.value),
    )
    data.expires_at = d.toISOString()
  }
  emit('save', data)
}
</script>

<template>
  <Dialog :open="open" @update:open="open = $event">
    <DialogContent class="sm:max-w-sm">
      <DialogHeader>
        <DialogTitle>Ban IP</DialogTitle>
        <DialogDescription>Banned IPs cannot sign in to the system</DialogDescription>
      </DialogHeader>
      <div class="space-y-4">
        <div class="space-y-2">
          <Label for="ipban-ip">IP Address <span class="text-destructive">*</span></Label>
          <Input id="ipban-ip" v-model="ip" placeholder="e.g. 192.168.1.100" />
        </div>
        <div class="space-y-2">
          <Label for="ipban-reason">Ban Reason</Label>
          <Input id="ipban-reason" v-model="reason" placeholder="Optional" />
        </div>
        <div class="space-y-2">
          <Label>Banned Until</Label>
          <DatePicker v-model="expiresDate" placeholder="Select a date" :min-value="today(getLocalTimeZone())" />
          <div class="flex items-center gap-2">
            <Select v-model="expiresHour" :disabled="!expiresDate">
              <SelectTrigger class="w-full">
                <SelectValue placeholder="Hour" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="h in hours" :key="h" :value="h">{{ h }}</SelectItem>
              </SelectContent>
            </Select>
            <span class="text-muted-foreground">:</span>
            <Select v-model="expiresMinute" :disabled="!expiresDate">
              <SelectTrigger class="w-full">
                <SelectValue placeholder="Minute" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="m in minutes" :key="m" :value="m">{{ m }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <p class="text-xs text-muted-foreground">Leave the date empty for a permanent ban</p>
        </div>
      </div>
      <DialogFooter>
        <Button variant="outline" @click="open = false">Cancel</Button>
        <Button @click="handleSave">Ban</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
