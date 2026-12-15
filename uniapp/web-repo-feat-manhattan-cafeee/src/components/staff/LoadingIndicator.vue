<script setup lang="ts">
withDefaults(defineProps<{
  text?: string
}>(), {
  text: 'Loading...',
})
</script>

<template>
  <view class="loading-indicator">
    <text class="spinner i-carbon-circle-dash" />
    <text v-if="text" class="loading-text">
      {{ text }}
    </text>
  </view>
</template>

<style lang="scss" scoped>
.loading-indicator {
  @include app-flex-center;
  gap: 12rpx;
  padding: 32rpx 0;
}
.spinner {
  font-size: 36rpx;
  color: $app-text-hint;
  animation: app-spin $app-anim-spin linear infinite;
}
.loading-text {
  font-size: $app-font-sm;
  color: $app-text-hint;
}
</style>
