<script setup lang="ts">
import { Pin, PinOff } from '@lucide/vue'

defineProps<{
  pinned: 'left' | 'right' | null
}>()

const emit = defineEmits<{
  'update:pinned': [value: 'left' | 'right' | null]
}>()
</script>

<template>
  <div class="flex items-center gap-px">
    <button
      class="inline-flex items-center justify-center size-5 rounded hover:bg-muted"
      :class="pinned === 'left' ? 'text-primary bg-muted' : 'text-muted-foreground'"
      @click="emit('update:pinned', pinned === 'left' ? null : 'left')"
    >
      <Pin class="size-3" :class="{ 'text-primary': pinned === 'left' }" />
    </button>
    <button
      class="inline-flex items-center justify-center size-5 rounded hover:bg-muted"
      :class="pinned === null ? '' : 'text-muted-foreground'"
      @click="emit('update:pinned', null)"
    >
      <PinOff class="size-3" />
    </button>
    <button
      class="inline-flex items-center justify-center size-5 rounded hover:bg-muted"
      :class="pinned === 'right' ? 'text-primary bg-muted' : 'text-muted-foreground'"
      @click="emit('update:pinned', pinned === 'right' ? null : 'right')"
    >
      <Pin class="size-3 rotate-90" :class="{ 'text-primary': pinned === 'right' }" />
    </button>
  </div>
</template>
