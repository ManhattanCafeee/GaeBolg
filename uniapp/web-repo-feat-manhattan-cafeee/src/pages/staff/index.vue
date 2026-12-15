<script setup lang="ts">
import { PP } from '@/router/config'
import { useUserStore } from '@/stores/user'

definePage({
  layout: 'staff',
  type: 'home',
  style: { navigationStyle: 'custom', navigationBarTitleText: 'Dashboard' },
})

const userStore = useUserStore()

const todayStr = computed(() => {
  const d = new Date()
  const days = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const dt = String(d.getDate()).padStart(2, '0')
  return `${y}.${m}.${dt} · ${days[d.getDay()]}`
})
const greetingText = computed(() => {
  const h = new Date().getHours()
  if (h < 12)
    return 'Good morning'
  if (h < 18)
    return 'Good afternoon'
  return 'Good evening'
})

const displayName = computed(() => userStore.info?.name || userStore.info?.username || '')
const storeLabel = computed(() => userStore.storeLabel || 'No store assigned')

function goProfile() {
  uni.switchTab({ url: PP.staff.profile })
}

onShow(() => {
  userStore.fetchMe().catch(() => {})
})
</script>

<template>
  <view class="workbench-page">
    <view class="workbench-header">
      <text class="workbench-greeting">
        {{ greetingText }}, {{ displayName }}
      </text>
      <text class="workbench-date">
        {{ todayStr }}
      </text>
    </view>

    <view class="workbench-card">
      <text class="card-label">
        Current store
      </text>
      <text class="card-value">
        {{ storeLabel }}
      </text>
    </view>

    <view class="workbench-actions">
      <view class="action-item" @click="goProfile">
        <text class="action-title">
          Profile
        </text>
        <text class="action-desc">
          Profile & Settings
        </text>
      </view>
    </view>
  </view>
</template>

<style lang="scss" scoped>
.workbench-page {
  min-height: 100vh;
  background: $app-bg;
  padding: 32rpx;
  box-sizing: border-box;
}
.workbench-header {
  display: flex;
  flex-direction: column;
  gap: 8rpx;
  margin-bottom: 32rpx;
}
.workbench-greeting {
  font-size: $app-font-2xl;
  font-weight: 700;
  color: $app-text;
}
.workbench-date {
  font-size: $app-font-sm;
  color: $app-text-sub;
}
.workbench-card {
  background: $app-card;
  border: 1rpx solid $app-border;
  border-radius: $app-r-lg;
  padding: 24rpx;
  margin-bottom: 32rpx;
}
.card-label {
  display: block;
  font-size: $app-font-sm;
  color: $app-text-sub;
  margin-bottom: 8rpx;
}
.card-value {
  font-size: $app-font-lg;
  font-weight: 600;
  color: $app-text;
}
.workbench-actions {
  display: flex;
  flex-direction: column;
  gap: 16rpx;
}
.action-item {
  background: $app-card;
  border: 1rpx solid $app-border;
  border-radius: $app-r-lg;
  padding: 24rpx;
  display: flex;
  flex-direction: column;
  gap: 4rpx;
}
.action-title {
  font-size: $app-font-base;
  font-weight: 600;
  color: $app-text;
}
.action-desc {
  font-size: $app-font-sm;
  color: $app-text-sub;
}
</style>
