<script setup lang="ts">
import { Image, Video, X, Link, Trash2, Search, Loader2 } from '@lucide/vue'
import type { Db_media, Orms_page_db_media, TicketIn } from '@ws/apisdk/lib/api/globals'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'

definePageMeta({ auth: 'authenticated' as const, permissions: ['media.manage'] })
useHead({ title: 'Media Management' })

const notify = useNotify()

type ModuleFilter = 'all' | TicketIn['module']

// Module badge labels (correspond to the backend ModuleWhitelist)
const MODULE_LABELS: Record<TicketIn['module'], string> = {
  spu: 'Product images',
  allocation: 'Allocation vouchers',
  avatar: 'Avatar',
  media: 'Media library',
}

interface MediaItem extends Db_media {
  preview: string
  created_at?: string
}

const page = ref(1)
const size = 16
const total = ref(0)
const items = ref<MediaItem[]>([])
const loading = ref(true)
const keyword = ref('')
const moduleFilter = ref<ModuleFilter>('all')
const deleting = ref(false)
const deletingItem = ref<MediaItem | null>(null)
const deleteOpen = ref(false)
const previewItem = ref<MediaItem | null>(null)
const previewOpen = ref(false)

// upload
const imgUploading = ref(false)
const vidUploading = ref(false)

async function fetchList() {
  loading.value = true
  try {
    const params: Record<string, unknown> = { page: page.value, size }
    if (keyword.value) params.keyword = keyword.value
    if (moduleFilter.value !== 'all') params.module = moduleFilter.value
    const resp = (await Apis.aRootMedia.Media__list({ params }).send()) as Orms_page_db_media
    items.value =
      resp.content?.map(
        (m) =>
          ({
            ...m,
            preview: m.preview ?? '/media/' + m.filename, // backend returns a signed URL; fall back for pre-existing local files
          }) as MediaItem,
      ) ?? []
    total.value = resp.total ?? 0
  } catch (err) {
    notify.apiError(err, 'Failed to fetch list')
  } finally {
    loading.value = false
  }
}

async function uploadImg(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  imgUploading.value = true
  try {
    await useOssUpload('media').uploadImage(file)
    notify.success('Image upload succeeded')
    fetchList()
  } catch (err) {
    notify.apiError(err, 'Upload failed')
  } finally {
    imgUploading.value = false
    input.value = ''
  }
}

async function uploadVid(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  vidUploading.value = true
  try {
    await useOssUpload('media').uploadVideo(file)
    notify.success('Video upload succeeded')
    fetchList()
  } catch (err) {
    notify.apiError(err, 'Upload failed')
  } finally {
    vidUploading.value = false
    input.value = ''
  }
}

function openPreview(item: MediaItem) {
  previewItem.value = item
  previewOpen.value = true
}

function closePreview() {
  previewOpen.value = false
  previewItem.value = null
}

function openDelete(item: MediaItem) {
  deletingItem.value = item
  deleteOpen.value = true
}

function closeDelete() {
  deleteOpen.value = false
  deletingItem.value = null
}

async function handleDelete() {
  if (!deletingItem.value) return
  deleting.value = true
  try {
    await Apis.aRootMedia.Media__remove({ pathParams: { id: deletingItem.value.id! } }).send()
    notify.success('Deleted')
    closeDelete()
    fetchList()
  } catch (err) {
    notify.apiError(err, 'Delete failed')
  } finally {
    deleting.value = false
  }
}

function copyUrl(preview: string) {
  // preview is an absolute URL (OSS signed URL) or a legacy /media/ relative path (prefix with origin)
  navigator.clipboard
    .writeText(preview.startsWith('http') ? preview : window.location.origin + preview)
    .then(() => {
      notify.success('Link copied')
    })
    .catch(() => {
      notify.error('Copy failed')
    })
}

function formatSize(bytes: number): string {
  if (!bytes) return '-'
  const units = ['B', 'KB', 'MB', 'GB']
  let i = 0
  let n = bytes
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return n.toFixed(i > 0 ? 1 : 0) + ' ' + units[i]
}

function isVideo(item: MediaItem) {
  return item.filename?.endsWith('.mp4') || item.mime_type?.startsWith('video/') || false
}

function onPageChange(p: number) {
  page.value = p
  fetchList()
}
function onModuleChange(v: unknown) {
  moduleFilter.value = v as ModuleFilter
  page.value = 1
  fetchList()
}
function doSearch() {
  page.value = 1
  fetchList()
}

watch(
  keyword,
  (() => {
    let timer: ReturnType<typeof setTimeout>
    return () => {
      clearTimeout(timer)
      timer = setTimeout(doSearch, 300)
    }
  })(),
)

onMounted(fetchList)
</script>

<template>
  <div class="space-y-4">
    <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
      <Card size="sm">
        <CardHeader>
          <CardTitle><Image class="mr-1 inline size-4" /> Image Upload</CardTitle>
          <CardDescription>Supports jpg, png, jpeg, webp</CardDescription>
        </CardHeader>
        <CardContent>
          <Button variant="outline" :disabled="imgUploading" as-child class="w-full">
            <label class="cursor-pointer">
              <Loader2 v-if="imgUploading" class="mr-1 size-3 animate-spin" />
              {{ imgUploading ? 'Uploading...' : 'Select image' }}
              <input type="file" accept=".jpg,.jpeg,.png,.webp" class="hidden" @change="uploadImg" />
            </label>
          </Button>
        </CardContent>
      </Card>

      <Card size="sm">
        <CardHeader>
          <CardTitle><Video class="mr-1 inline size-4" /> Video Upload</CardTitle>
          <CardDescription>Supports mp4 format</CardDescription>
        </CardHeader>
        <CardContent>
          <Button variant="outline" :disabled="vidUploading" as-child class="w-full">
            <label class="cursor-pointer">
              <Loader2 v-if="vidUploading" class="mr-1 size-3 animate-spin" />
              {{ vidUploading ? 'Uploading...' : 'Select video' }}
              <input type="file" accept=".mp4" class="hidden" @change="uploadVid" />
            </label>
          </Button>
        </CardContent>
      </Card>
    </div>

    <Card>
      <div class="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <Tabs :model-value="moduleFilter" @update:model-value="onModuleChange">
          <TabsList class="h-7">
            <TabsTrigger value="all" class="h-7 px-3 text-xs">All</TabsTrigger>
            <TabsTrigger v-for="(label, m) in MODULE_LABELS" :key="m" :value="m" class="h-7 px-3 text-xs">
              {{ label }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
        <p class="text-sm text-muted-foreground">{{ total }} files in total</p>
        <div class="flex-1" />
        <div class="relative w-48">
          <Search class="absolute left-2 top-1/2 size-3 -translate-y-1/2 text-muted-foreground" />
          <Input v-model="keyword" placeholder="Search file name..." class="h-7 pl-7 text-xs" @keyup.enter="doSearch" />
        </div>
      </div>

      <div v-if="loading" class="grid grid-cols-2 gap-3 p-3 sm:grid-cols-3 lg:grid-cols-4">
        <Skeleton v-for="i in 8" :key="i" class="aspect-square rounded-lg" />
      </div>

      <div v-else-if="items.length === 0" class="flex flex-col items-center justify-center py-16 text-muted-foreground">
        <Image class="mb-2 size-10" />
        <p class="text-sm">No media files</p>
      </div>

      <div v-else class="grid grid-cols-2 gap-3 p-3 sm:grid-cols-3 lg:grid-cols-4">
        <div
          v-for="item in items"
          :key="item.id"
          class="group relative cursor-pointer overflow-hidden rounded-lg border bg-muted/20"
          @click="openPreview(item)"
        >
          <div v-if="isVideo(item)" class="flex aspect-square items-center justify-center bg-muted">
            <Video class="size-10 text-muted-foreground" />
          </div>
          <img v-else :src="item.preview" class="aspect-square w-full object-cover" loading="lazy" />

          <span
            v-if="item.module"
            class="absolute left-2 top-2 rounded bg-black/50 px-1.5 py-0.5 text-[10px] leading-none text-white backdrop-blur-sm"
          >
            {{ MODULE_LABELS[item.module as TicketIn['module']] || item.module }}
          </span>

          <div
            class="absolute inset-x-0 bottom-0 flex items-center justify-end gap-1 bg-gradient-to-t from-black/60 to-transparent p-2 opacity-0 transition-opacity group-hover:opacity-100"
          >
            <Button
              variant="ghost"
              size="icon-sm"
              class="text-white hover:bg-white/20"
              aria-label="Copy link"
              @click.stop="copyUrl(item.preview)"
            >
              <Link class="size-3.5" />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              class="text-white hover:bg-red-500/50"
              aria-label="Delete"
              @click.stop="openDelete(item)"
            >
              <Trash2 class="size-3.5" />
            </Button>
          </div>
        </div>
      </div>

      <div v-if="total > size" class="flex justify-center border-t px-3 py-2">
        <AppPagination :page="page" :total="total" :size="size" @change="onPageChange" />
      </div>
    </Card>

    <Dialog :open="previewOpen" @update:open="previewOpen = $event">
      <DialogContent class="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle class="truncate text-sm">{{ previewItem?.original_name || previewItem?.filename }}</DialogTitle>
        </DialogHeader>
        <div
          v-if="previewItem"
          class="flex max-h-[70vh] items-center justify-center overflow-auto rounded-lg bg-muted/30"
        >
          <video v-if="isVideo(previewItem)" :src="previewItem.preview" controls class="max-h-[65vh] max-w-full" />
          <img v-else :src="previewItem.preview" class="max-h-[65vh] max-w-full object-contain" />
        </div>
        <div class="text-xs text-muted-foreground space-y-0.5">
          <p>
            {{ previewItem?.filename }}
            <span v-if="previewItem?.file_size"> · {{ formatSize(previewItem.file_size) }}</span>
          </p>
          <p v-if="previewItem?.created_at">Uploaded at: {{ previewItem.created_at.slice(0, 16).replace('T', ' ') }}</p>
        </div>
        <DialogFooter>
          <Button variant="outline" size="sm" @click="copyUrl(previewItem!.preview)"
            ><Link class="mr-1 size-3" /> Copy link</Button
          >
          <Button variant="outline" size="sm" class="text-destructive" @click="openDelete(previewItem!)"
            ><Trash2 class="mr-1 size-3" /> Delete</Button
          >
          <Button variant="ghost" size="sm" @click="closePreview"><X class="mr-1 size-3" /> Close</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <ConfirmDelete
      v-model:open="deleteOpen"
      :loading="deleting"
      :description="'Permanently delete this file?' + (deletingItem?.original_name || deletingItem?.filename || '')"
      @confirm="handleDelete"
    />
  </div>
</template>
