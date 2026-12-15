<script setup lang="ts">
defineProps<{
  show: boolean
  title?: string
}>()

const emit = defineEmits<{
  close: []
}>()
</script>

<template>
  <view
    v-if="show"
    class="overlay"
    @click="emit('close')"
  >
    <view
      class="sheet"
      @click.stop
    >
      <view class="sheet-header">
        <text class="sheet-title">
          {{ title || '' }}
        </text>
        <view
          class="sheet-close"
          @click="emit('close')"
        >
          <text class="i-carbon-close text-[36rpx] text-app-text-hint" />
        </view>
      </view>
      <scroll-view
        class="sheet-body"
        scroll-y
      >
        <slot />
      </scroll-view>
      <view
        v-if="$slots.footer"
        class="sheet-footer"
      >
        <slot name="footer" />
      </view>
    </view>
  </view>
</template>

<style lang="scss" scoped>
.overlay {
  position: fixed;
  inset: 0;
  background: $app-overlay;
  z-index: 200;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  animation: sheet-fade-in $app-anim-base ease-out;
}

@keyframes sheet-fade-in {
  from { opacity: 0; }
  to { opacity: 1; }
}
@keyframes sheet-slide-up {
  from { transform: translateY(100%); }
  to { transform: translateY(0); }
}

.sheet {
  animation: sheet-slide-up $app-anim-sheet ease-out;
  background: $app-card;
  border-radius: $app-r-2xl $app-r-2xl 0 0;
  max-height: 70vh;
  display: flex;
  flex-direction: column;
}

.sheet-header {
  @include app-flex-between;
  padding: 24rpx 32rpx;
  border-bottom: 1rpx solid $app-divider;
}
.sheet-title {
  font-size: $app-font-lg;
  font-weight: 600;
  color: $app-text;
}
.sheet-close {
  @include app-flex-center;
  width: 56rpx;
  height: 56rpx;
}
.sheet-body {
  flex: 1;
  padding: 24rpx 32rpx;
}
.sheet-footer {
  padding: 16rpx 32rpx;
  @include app-safe-bottom;
  border-top: 1rpx solid $app-divider;
}
</style>
