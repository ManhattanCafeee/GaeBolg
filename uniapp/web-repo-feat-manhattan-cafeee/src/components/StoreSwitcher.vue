<script setup lang="ts">
import { useUserStore } from '@/stores/user'

const userStore = useUserStore()

function handleSwitch() {
  const stores = userStore.info?.stores || []
  const itemList = ['All Stores', ...stores.map(s => s.name)]

  uni.showActionSheet({
    itemList,
    success(res) {
      if (res.tapIndex === 0) {
        userStore.activeStoreId = null
      }
      else {
        const store = stores[res.tapIndex - 1]
        if (store) {
          userStore.activeStoreId = store.id
        }
      }
    },
  })
}
</script>

<template>
  <view v-if="userStore.hasMultipleStores" class="store-switcher" @tap="handleSwitch">
    <text class="store-name">
      {{ userStore.storeLabel }}
    </text>
    <text class="store-arrow i-carbon-chevron-down" />
  </view>
</template>

<style lang="scss" scoped>
.store-switcher {
  display: flex;
  align-items: center;
  gap: 4rpx;
}

.store-name {
  font-size: $app-font-base;
  font-weight: 500;
  color: $app-text;
}

.store-arrow {
  font-size: $app-font-sm;
  color: $app-text-sub;
}
</style>
