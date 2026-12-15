<script setup lang="ts">
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'

const { activeStoreId, availableStores, storeLabel, setActiveStore } = useActiveStore()

// Only show when user has multiple stores
const show = computed(() => (availableStores.value?.length ?? 0) > 1)

const selectValue = computed({
  get: () => (activeStoreId.value === null ? '_all' : String(activeStoreId.value)),
  set: (v: string) => {
    if (v === '_all') setActiveStore(null)
    else setActiveStore(Number(v))
  },
})
</script>

<template>
  <ClientOnly>
    <Select v-if="show" :model-value="selectValue" @update:model-value="selectValue = $event as string">
      <SelectTrigger class="h-7 w-auto min-w-28 gap-1 border-0 bg-transparent px-2 text-xs hover:bg-accent">
        <SelectValue :placeholder="storeLabel" />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="_all">All Stores</SelectItem>
        <SelectItem v-for="s in availableStores" :key="s.id" :value="String(s.id)">
          {{ s.name }}
        </SelectItem>
      </SelectContent>
    </Select>
  </ClientOnly>
</template>
