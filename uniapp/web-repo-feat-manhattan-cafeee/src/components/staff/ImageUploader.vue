<script setup lang="ts">
import type { CompressCanvasNode } from '@/composables/useImageCompress'
import { getCurrentInstance, ref, watch } from 'vue'
import { useOssUpload } from '@/composables/useOssUpload'

const props = defineProps<{
  modelValue?: ImageItem[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: ImageItem[]]
}>()

// Capture instance at setup top level: getCurrentInstance() returns null in async callbacks
const instance = getCurrentInstance()

interface ImageItem {
  preview: string
  url: string
  note: string
}

const images = ref<ImageItem[]>(props.modelValue ?? [])
// Upload busy flag: prevents re-triggering image picking during sequential multi-upload
const uploading = ref(false)

watch(() => props.modelValue, (val) => {
  images.value = val ?? []
})

function emitUpdate() {
  emit('update:modelValue', [...images.value])
}

interface PickedFile {
  path: string
  name?: string
}

function chooseAndUpload() {
  if (uploading.value)
    return
  // #ifdef MP-WEIXIN
  uni.chooseMedia({
    count: 9,
    mediaType: ['image'],
    sourceType: ['album', 'camera'],
    sizeType: ['compressed'],
    success: (res) => {
      const files: PickedFile[] = (res.tempFiles ?? [])
        .filter(f => !!f.tempFilePath)
        .map(f => ({ path: f.tempFilePath }))
      if (files.length)
        uploadFiles(files)
    },
    fail: (err) => {
      console.warn('Failed to pick image', err)
    },
  })
  // #endif
  // #ifdef H5
  uni.chooseImage({
    count: 9,
    sizeType: ['compressed'],
    sourceType: ['album', 'camera'],
    success: (res) => {
      // On H5, tempFiles are File objects (array or single value) with a name; an undefined name falls back
      const list = Array.isArray(res.tempFiles) ? res.tempFiles : [res.tempFiles]
      const paths = Array.isArray(res.tempFilePaths) ? res.tempFilePaths : [res.tempFilePaths]
      const files: PickedFile[] = paths.map((path, i) => ({
        path,
        name: (list[i] as { name?: string } | undefined)?.name,
      }))
      if (files.length)
        uploadFiles(files)
    },
    fail: (err) => {
      console.warn('Failed to pick image', err)
    },
  })
  // #endif
}

async function uploadFiles(files: PickedFile[]) {
  uploading.value = true
  uni.showLoading({ title: 'Uploading...', mask: true })
  const failures: string[] = []
  try {
    // Sequential upload: MP compression shares the hidden canvas node in this component; serialize to avoid concurrent node contention
    for (const f of files) {
      try {
        const resp = await useOssUpload({ getCanvas: getCanvasNode, module: 'media' }).uploadImage(f.path, f.name)
        images.value.push({ preview: resp.preview, url: resp.preview, note: '' })
      }
      catch (e: unknown) {
        // A single failure does not discard the other picked images; collect and report together
        failures.push(e instanceof Error ? e.message : 'Image upload failed')
      }
    }
    emitUpdate()
  }
  finally {
    uni.hideLoading()
    uploading.value = false
  }
  if (failures.length > 0) {
    // Hide loading before showing the toast so the WeChat loading dismissal does not swallow the message
    const title = failures.length === 1
      ? failures[0]
      : `${failures.length} uploads failed, ${files.length - failures.length} succeeded`
    uni.showToast({ title, icon: 'none' })
  }
}

// Dual-platform branches: the function body must exist in H5 builds (the call site useOssUpload({ getCanvas: getCanvasNode })
// is outside conditional compilation; a single-branch definition would be stripped entirely, causing an H5 upload ReferenceError)
function getCanvasNode(): Promise<CompressCanvasNode> {
  // #ifdef MP-WEIXIN
  return new Promise((resolve, reject) => {
    if (!instance?.proxy) {
      reject(new Error('Component instance unavailable'))
      return
    }
    const query = uni.createSelectorQuery().in(instance.proxy)
    query.select('#compress-canvas').node((res) => {
      const info = res as unknown as { node?: WechatMiniprogram.Canvas }
      if (info.node) {
        resolve({ node: info.node })
      }
      else {
        reject(new Error('Failed to get canvas node'))
      }
    })
  })
  // #endif
  // #ifdef H5
  return Promise.reject(new Error('H5 does not need a canvas node'))
  // #endif
}

function removeImage(idx: number) {
  images.value.splice(idx, 1)
  emitUpdate()
}

function previewImage(img: ImageItem) {
  const urls = images.value.map(i => i.url)
  const current = urls.indexOf(img.url)
  uni.previewImage({ urls, current: current >= 0 ? current : 0 })
}
</script>

<template>
  <view class="image-uploader">
    <!-- #ifdef MP-WEIXIN -->
    <!-- Hidden canvas for compression (must be rendered, so positioned off-screen instead of display:none) -->
    <canvas id="compress-canvas" type="2d" class="compress-canvas" />
    <!-- #endif -->
    <view v-if="images.length > 0" class="image-grid">
      <view v-for="(img, idx) in images" :key="idx" class="image-item">
        <image :src="img.preview" mode="aspectFill" class="image-thumb" @click="previewImage(img)" />
        <input
          v-model="img.note"
          class="image-note-input"
          placeholder="Remark"
        >
        <view class="image-remove" @click="removeImage(idx)">
          <text class="i-carbon-trash-can text-[28rpx] text-red-400" />
        </view>
      </view>
    </view>
    <view class="add-btn" @click="chooseAndUpload">
      <text class="i-carbon-add text-[40rpx] text-app-text-hint" />
      <text class="add-text">
        Add image
      </text>
    </view>
  </view>
</template>

<style lang="scss" scoped>
.compress-canvas {
  position: fixed;
  left: -9999px;
  top: 0;
  width: 300px;
  height: 300px;
}

.image-uploader {
  display: flex;
  flex-direction: column;
  gap: 16rpx;
}

.image-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 16rpx;
}

.image-item {
  position: relative;
  width: 160rpx;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8rpx;
  background: $app-bg;
  border-radius: $app-r-md;
  padding: 8rpx;
  border: 1rpx solid $app-divider;
}

.image-thumb {
  width: 140rpx;
  height: 140rpx;
  border-radius: $app-r-sm;
}

.image-note-input {
  width: 100%;
  height: 48rpx;
  font-size: $app-font-xs;
  text-align: center;
  background: $app-card;
  border-radius: $app-r-sm;
  padding: 0 8rpx;
}

.image-remove {
  position: absolute;
  top: 0;
  right: 0;
  width: 40rpx;
  height: 40rpx;
  display: flex;
  align-items: center;
  justify-content: center;
}

.add-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8rpx;
  height: 80rpx;
  border: 1rpx dashed $app-divider;
  border-radius: $app-r-md;
}

.add-text {
  font-size: $app-font-sm;
  color: $app-text-hint;
}
</style>
