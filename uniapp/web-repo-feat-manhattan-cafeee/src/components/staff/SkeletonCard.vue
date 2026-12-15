<script setup lang="ts">
defineProps<{
  lines?: number
}>()
</script>

<template>
  <view class="skeleton-card">
    <view class="flex items-center gap-3">
      <SkeletonBlock width="80rpx" height="80rpx" rounded="12rpx" />
      <view class="flex flex-1 flex-col gap-2">
        <SkeletonBlock width="60%" height="32rpx" />
        <SkeletonBlock width="40%" height="24rpx" />
      </view>
      <SkeletonBlock width="100rpx" height="40rpx" />
    </view>
    <view v-if="(lines || 1) > 1" class="mt-3 flex flex-col gap-2">
      <SkeletonBlock
        v-for="i in (lines || 1) - 1"
        :key="i"
        width="80%"
        height="24rpx"
      />
    </view>
  </view>
</template>

<style lang="scss" scoped>
.skeleton-card {
  padding: 24rpx;
  margin: 16rpx;
  background: $app-card;
  border-radius: $app-r-lg;
  border: 1rpx solid $app-border;
}
</style>
