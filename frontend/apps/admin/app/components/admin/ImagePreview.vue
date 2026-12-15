<script setup lang="ts">
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { Dialog, DialogContent } from '@/components/ui/dialog'

interface ImageRef {
  url: string
  note?: string
}

const open = defineModel<boolean>('open', { default: false })

const props = defineProps<{
  images: ImageRef[]
  initialIndex?: number
}>()

const currentIndex = ref(Math.max(0, Math.min(props.initialIndex ?? 0, props.images.length - 1)))

const currentImage = computed(() => props.images[currentIndex.value] ?? null)

const hasMultiple = computed(() => props.images.length > 1)

function goPrev() {
  if (currentIndex.value > 0) currentIndex.value--
}

function goNext() {
  if (currentIndex.value < props.images.length - 1) currentIndex.value++
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowLeft') goPrev()
  else if (e.key === 'ArrowRight') goNext()
  else if (e.key === 'Escape') open.value = false
}

watch(
  open,
  (v) => {
    if (v) {
      currentIndex.value = Math.max(0, Math.min(props.initialIndex ?? 0, props.images.length - 1))
      document.addEventListener('keydown', onKeydown)
    } else {
      document.removeEventListener('keydown', onKeydown)
    }
  },
  { immediate: true },
)

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <Dialog :open="open" @update:open="open = $event">
    <DialogContent class="sm:max-w-3xl">
      <div v-if="currentImage" class="flex flex-col items-center gap-3">
        <div class="flex w-full items-center justify-center gap-2">
          <Button
            v-if="hasMultiple"
            variant="ghost"
            size="icon"
            class="shrink-0"
            :disabled="currentIndex === 0"
            @click="goPrev"
          >
            <ChevronLeft class="size-5" />
          </Button>

          <div class="flex max-h-[70vh] items-center justify-center overflow-hidden rounded-lg bg-muted/10">
            <img
              :src="currentImage.url"
              :alt="currentImage.note || 'Preview image'"
              class="max-h-[65vh] max-w-full object-contain"
            />
          </div>

          <Button
            v-if="hasMultiple"
            variant="ghost"
            size="icon"
            class="shrink-0"
            :disabled="currentIndex >= images.length - 1"
            @click="goNext"
          >
            <ChevronRight class="size-5" />
          </Button>
        </div>

        <div v-if="hasMultiple" class="text-xs text-muted-foreground">{{ currentIndex + 1 }} / {{ images.length }}</div>

        <p v-if="currentImage.note" class="text-sm text-muted-foreground text-center max-w-md">
          {{ currentImage.note }}
        </p>
      </div>
    </DialogContent>
  </Dialog>
</template>
