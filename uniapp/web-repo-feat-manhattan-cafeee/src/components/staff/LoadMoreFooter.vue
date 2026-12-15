<script setup lang="ts">
defineProps<{
  loading: boolean
  finished: boolean
  total: number
}>()
</script>

<template>
  <LoadingIndicator v-if="loading" text="Loading..." />
  <view v-if="finished && total > 0" class="load-footer-end">
    <text>— Showing all {{ total }} items —</text>
  </view>
</template>

<style lang="scss" scoped>
.load-footer-end {
  text-align: center;
  padding: $app-space-lg;
  font-size: $app-font-sm;
  color: $app-text-hint;
}
</style>
