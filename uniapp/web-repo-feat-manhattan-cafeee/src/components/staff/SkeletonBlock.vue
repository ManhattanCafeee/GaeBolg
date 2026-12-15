<script setup lang="ts">
defineProps<{
  width?: string
  height?: string
  rounded?: string
}>()
</script>

<template>
  <view
    class="skeleton-block animate-shimmer"
    :style="{
      width: width || '100%',
      height: height || '32rpx',
      borderRadius: rounded || '8rpx',
    }"
  />
</template>

<style lang="scss" scoped>
.skeleton-block {
  background: linear-gradient(90deg, $app-divider 25%, $app-border 50%, $app-divider 75%);
  background-size: 200% 100%;
}
.animate-shimmer {
  animation: shimmer $app-anim-shimmer infinite;
}
@keyframes shimmer {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}
</style>
