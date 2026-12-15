<script lang="ts" setup>
function handleClickGithub() {
  if (window?.open) {
    window.open('https://github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee')
  }
  else {
    uni.showToast({
      icon: 'none',
      title: 'Please open in a browser',
    })
  }
}
</script>

<template>
  <view text="xl gray4" m-5 flex items-center justify-center gap-3>
    <navigator url="/pages/index" open-type="redirect">
      <view i-carbon-campsite />
    </navigator>

    <view cursor-pointer @click="handleClickGithub">
      <view i-carbon:logo-github />
    </view>
  </view>
</template>
