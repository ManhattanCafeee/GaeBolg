<script setup lang="ts">
import type { CompressCanvasNode } from '@/composables/useImageCompress'
import { getCurrentInstance } from 'vue'
import Apis from '@/api/generated'
import { API_BASE_URL } from '@/api/generated/index'
import { useOssUpload } from '@/composables/useOssUpload'
import { PP } from '@/router/config'
import { useAuthStore } from '@/stores/auth'
import { useUserStore } from '@/stores/user'

definePage({
  layout: 'staff',
  style: { navigationBarTitleText: 'Profile' },
})

// Capture instance at setup top level: getCurrentInstance() returns null in async callbacks
const instance = getCurrentInstance()

const userStore = useUserStore()
const authStore = useAuthStore()
const uploading = ref(false)
const editingNickname = ref(false)
const savingNickname = ref(false)
const nicknameDraft = ref('')

/** Current default store name */
const defaultStoreName = computed(() => {
  const stores = userStore.info?.stores
  const storeId = userStore.info?.store_id
  if (!stores || !storeId)
    return ''
  return stores.find(s => s.id === storeId)?.name || ''
})

/** Full avatar URL */
const avatarUrl = computed(() => {
  const url = userStore.info?.avatar_url
  if (!url)
    return ''
  if (url.startsWith('http'))
    return url
  return API_BASE_URL + url
})

/** Display nickname */
const displayNickname = computed(() => userStore.info?.wx_nickname || userStore.info?.name || '')

// #ifdef MP-WEIXIN
async function onChooseAvatar(e: any) {
  const tempUrl = e.detail?.avatarUrl
  if (!tempUrl)
    return
  await uploadAndSaveAvatar(tempUrl)
}
// #endif

// #ifdef H5
function onAvatarClick() {
  // H5: create hidden file input
  const input = document.createElement('input')
  input.type = 'file'
  input.accept = 'image/*'
  input.onchange = async (e: any) => {
    const file = e.target?.files?.[0]
    if (!file)
      return
    await uploadAndSaveAvatar(file)
  }
  input.click()
}
// #endif

async function uploadAndSaveAvatar(fileOrUrl: string | File) {
  if (uploading.value)
    return
  uploading.value = true
  try {
    // typeof guard: the File global does not exist in the WeChat Mini Program logic layer; direct instanceof throws ReferenceError
    const originalName = typeof File !== 'undefined' && fileOrUrl instanceof File ? fileOrUrl.name : undefined
    const data = await useOssUpload({ getCanvas: getCanvasNode, module: 'avatar' }).uploadImage(fileOrUrl, originalName)
    if (!data || !data.preview) {
      uni.showToast({ title: 'Upload failed', icon: 'none' })
      return
    }

    // Update profile
    await Apis.aAuth.Auth__updateProfile({
      data: { avatar_url: data.preview },
    })

    // Refresh local user info
    await userStore.fetchMe()
    uni.showToast({ title: 'Avatar updated', icon: 'success' })
  }
  catch (e: any) {
    uni.showToast({ title: e?.message || 'Upload failed', icon: 'none' })
  }
  finally {
    uploading.value = false
  }
}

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

function startEditNickname() {
  nicknameDraft.value = userStore.info?.wx_nickname || userStore.info?.name || ''
  editingNickname.value = true
}

async function onNicknameInput(e: any) {
  if (savingNickname.value)
    return
  const val: string = e.detail?.value || e.target?.value || ''
  if (!val || val === userStore.info?.wx_nickname) {
    editingNickname.value = false
    return
  }
  savingNickname.value = true
  try {
    await Apis.aAuth.Auth__updateProfile({ data: { nickname: val } })
    await userStore.fetchMe()
    uni.showToast({ title: 'Nickname updated', icon: 'success' })
  }
  catch (e: any) {
    uni.showToast({ title: e?.message || 'Save failed', icon: 'none' })
  }
  finally {
    editingNickname.value = false
    savingNickname.value = false
  }
}

function handleLogout() {
  authStore.logout()
  uni.reLaunch({ url: PP.login })
}
</script>

<template>
  <AppNavbar title="Profile" :fixed="false" />
  <view class="profile-page">
    <!-- #ifdef MP-WEIXIN -->
    <!-- Hidden canvas for compression (must be rendered, so positioned off-screen instead of display:none) -->
    <canvas id="compress-canvas" type="2d" class="compress-canvas" />
    <!-- #endif -->
    <view class="profile-header">
      <!-- Avatar area -->
      <!-- #ifdef MP-WEIXIN -->
      <button class="avatar-btn" open-type="chooseAvatar" :disabled="uploading" @chooseavatar="onChooseAvatar">
        <image v-if="avatarUrl" class="avatar-img" :src="avatarUrl" mode="aspectFill" />
        <view v-else class="avatar">
          <text class="avatar-text">
            {{ (userStore.info?.name || 'U').charAt(0) }}
          </text>
        </view>
        <view v-if="uploading" class="avatar-mask">
          <text class="i-carbon-circle-dash avatar-spin" />
        </view>
      </button>
      <!-- #endif -->
      <!-- #ifdef H5 -->
      <view class="avatar-btn" role="button" tabindex="0" @click="onAvatarClick" @keydown.enter="onAvatarClick" @keydown.space.prevent="onAvatarClick">
        <image v-if="avatarUrl" class="avatar-img" :src="avatarUrl" mode="aspectFill" />
        <view v-else class="avatar">
          <text class="avatar-text">
            {{ (userStore.info?.name || 'U').charAt(0) }}
          </text>
        </view>
        <view v-if="uploading" class="avatar-mask">
          <text class="i-carbon-circle-dash avatar-spin" />
        </view>
      </view>
      <!-- #endif -->

      <!-- Nickname -->
      <!-- #ifdef MP-WEIXIN -->
      <view v-if="editingNickname" class="nickname-edit">
        <input
          class="nickname-input" type="nickname" :value="nicknameDraft" :focus="true" :disabled="savingNickname"
          placeholder="Enter a nickname" @blur="onNicknameInput" @confirm="onNicknameInput"
        >
      </view>
      <text v-else class="profile-name" @click="startEditNickname">
        {{ displayNickname }}
      </text>
      <!-- #endif -->
      <!-- #ifdef H5 -->
      <view v-if="editingNickname" class="nickname-edit">
        <input
          class="nickname-input" type="text" :value="nicknameDraft" :focus="true" :disabled="savingNickname"
          placeholder="Enter a nickname" @blur="onNicknameInput" @confirm="onNicknameInput"
        >
      </view>
      <text v-else class="profile-name" @click="startEditNickname">
        {{ displayNickname }}
      </text>
      <!-- #endif -->

      <text class="profile-phone">
        {{ userStore.info?.phone || '-' }}
      </text>
      <text v-if="defaultStoreName" class="profile-store">
        {{ defaultStoreName }}
      </text>
    </view>

    <view class="menu-list">
      <view class="menu-item">
        <text class="menu-icon i-carbon-data-base" />
        <text class="menu-text">
          My performance
        </text>
        <text class="menu-arrow i-carbon-chevron-right" />
      </view>
      <view class="menu-item">
        <text class="menu-icon i-carbon-notification" />
        <text class="menu-text">
          Notifications
        </text>
        <text class="i-carbon-chevron-right menu-arrow" />
      </view>
      <view class="menu-item">
        <text class="menu-icon i-carbon-settings" />
        <text class="menu-text">
          Settings
        </text>
        <text class="i-carbon-chevron-right menu-arrow" />
      </view>
    </view>

    <view class="logout-area">
      <button class="logout-btn" @click="handleLogout">
        Sign Out
      </button>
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

.profile-page {
  min-height: 100vh;
  background: $app-bg;
}
.profile-header {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: $app-space-xl 0 $app-space-40;
  background: linear-gradient(135deg, $app-primary 0%, $app-primary-light 100%);
  margin-bottom: $app-space-md;
}
.avatar {
  @include app-flex-center;
  width: 120rpx;
  height: 120rpx;
  background: rgba($app-card, 0.15);
  border-radius: $app-r-full;
}
.avatar-text {
  font-size: $app-font-2xl;
  font-weight: 700;
  color: $app-card;
}

.avatar-btn {
  @include app-flex-center;
  width: 120rpx;
  height: 120rpx;
  border-radius: $app-r-full;
  margin-bottom: $app-space-20;
  padding: 0;
  background: transparent;
  border: none;
  position: relative;
  overflow: visible;
  &::after { border: none; }
}
.avatar-img {
  width: 120rpx;
  height: 120rpx;
  border-radius: $app-r-full;
}
.avatar-mask {
  @include app-flex-center;
  position: absolute;
  inset: 0;
  background: $app-overlay;
  border-radius: $app-r-full;
}
.avatar-spin {
  font-size: 44rpx;
  color: $app-card;
  animation: app-spin $app-anim-spin linear infinite;
}

.nickname-edit {
  margin-bottom: $app-space-xs;
}
.nickname-input {
  font-size: $app-font-xl;
  font-weight: 600;
  color: $app-card;
  text-align: center;
  height: 60rpx;
}
.profile-name {
  font-size: $app-font-xl;
  font-weight: 600;
  color: $app-card;
  margin-bottom: $app-space-xs;
}
.profile-phone {
  font-size: $app-font-sm;
  color: rgba($app-card, 0.6);
}
.profile-store {
  font-size: $app-font-xs;
  color: rgba($app-card, 0.5);
  margin-top: 6rpx;
}
.menu-list {
  @include app-card;
  margin: 0 $app-space-sm;
  padding: 0;
}
.menu-item {
  @include app-flex-between;
  padding: 28rpx $app-space-md;
  border-bottom: 1rpx solid $app-divider;
}
.menu-item:last-child {
  border-bottom: none;
}
.menu-icon {
  font-size: 36rpx;
  color: $app-primary;
  margin-right: $app-space-sm;
}
.menu-text {
  flex: 1;
  font-size: $app-font-base;
  color: $app-text;
}
.menu-arrow {
  font-size: 32rpx;
  color: $app-text-hint;
}
.logout-area {
  padding: $app-space-xl $app-space-lg;
}
.logout-btn {
  width: 100%;
  height: 88rpx;
  display: flex;
  align-items: center;
  justify-content: center;
  background: $app-card;
  color: $app-danger;
  font-size: $app-font-base;
  border-radius: $app-r-xl;
  border: 1rpx solid $app-border;
}
</style>
