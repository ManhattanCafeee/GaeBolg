<script setup lang="ts">
import type { SignInResp } from '@/api/generated/globals'
import Apis from '@/api/generated'
import { useAuthStore } from '@/stores/auth'
import { useUserStore } from '@/stores/user'

definePage({
  layout: 'staff',
  style: { navigationBarTitleText: 'Sign In' },
})

const loading = ref(false)
const authStore = useAuthStore()
const userStore = useUserStore()

const showBindForm = ref(false)
const username = ref('')
const password = ref('')

// #ifdef H5
// Development environment: prefill seed admin (backend empty-DB seed admin/123456)
username.value = 'admin'
password.value = '123456'
// #endif

async function afterLogin(resp: SignInResp) {
  if (!resp?.token) {
    throw new Error('Sign-in failed: server returned no credentials')
  }
  authStore.setState(resp)
  try {
    await userStore.fetchMe()
  }
  catch { /* me fetch non-critical */ }
  uni.reLaunch({ url: '/pages/staff/index' })
}

async function handleWechatLogin() {
  if (loading.value)
    return
  loading.value = true
  try {
    // #ifdef MP-WEIXIN
    const loginRes = await uni.login({ provider: 'weixin' })
    if (!loginRes.code) {
      uni.showToast({ title: 'WeChat sign-in failed, please retry', icon: 'none' })
      return
    }
    const resp = await Apis.aAuth.Auth__signInWechat({
      data: { code: loginRes.code },
    })
    await afterLogin(resp)
    // #endif
  }
  catch (e: any) {
    // #ifdef MP-WEIXIN
    if (e?.message?.includes('WeChat account not bound')) {
      showBindForm.value = true
    }
    else {
      uni.showToast({ title: e?.message || 'Sign-in failed', icon: 'none' })
    }
    // #endif
  }
  finally {
    loading.value = false
  }
}

// #ifdef MP-WEIXIN
async function handleBindLogin() {
  if (loading.value)
    return
  if (!username.value || !password.value) {
    uni.showToast({ title: 'Enter username and password', icon: 'none' })
    return
  }
  loading.value = true
  try {
    const loginRes = await uni.login({ provider: 'weixin' })
    if (!loginRes.code) {
      uni.showToast({ title: 'WeChat sign-in failed, please retry', icon: 'none' })
      return
    }
    const resp = await Apis.aAuth.Auth__signInBind({
      data: { username: username.value, password: password.value, code: loginRes.code },
    })
    await afterLogin(resp)
  }
  catch (e: any) {
    uni.showToast({ title: e?.message || 'Bind failed', icon: 'none' })
  }
  finally {
    loading.value = false
  }
}
// #endif
// #ifdef H5
async function handleDevLogin() {
  if (loading.value)
    return
  loading.value = true
  try {
    const resp = await Apis.aAuth.AdminAuth__signIn({
      data: { username: username.value, password: password.value, encrypted: false },
    })
    await afterLogin(resp)
  }
  catch (e: any) {
    uni.showToast({ title: e?.message || 'Sign-in failed', icon: 'none' })
  }
  finally {
    loading.value = false
  }
}
// #endif

// #ifdef MP-WEIXIN
onMounted(() => {
  handleWechatLogin()
})
// #endif
</script>

<template>
  <AppNavbar title="Sign In" :fixed="false" />
  <view class="login-page">
    <view class="login-content">
      <view class="login-header">
        <text class="login-logo">
          T
        </text>
        <text class="login-title">
          Mobile
        </text>
        <!-- #ifdef MP-WEIXIN -->
        <text class="login-subtitle">
          One-tap WeChat sign-in
        </text>
        <button
          class="login-btn"
          :disabled="loading"
          @click="handleWechatLogin"
        >
          <text v-if="!loading">
            Sign in with WeChat
          </text>
          <text v-else>
            Signing in...
          </text>
        </button>
        <template v-if="showBindForm">
          <view class="form-card">
            <view class="form-item">
              <text class="form-label">
                Username
              </text>
              <input v-model="username" class="form-input" placeholder="Enter username">
            </view>
            <view class="form-item">
              <text class="form-label">
                Password
              </text>
              <input v-model="password" class="form-input" password placeholder="Enter password">
            </view>
          </view>
          <button
            class="login-btn"
            :disabled="loading"
            @click="handleBindLogin"
          >
            <text v-if="!loading">
              Sign in and bind WeChat
            </text>
            <text v-else>
              Binding...
            </text>
          </button>
        </template>
        <!-- #endif -->
        <!-- #ifdef H5 -->
        <text class="login-subtitle">
          Development environment
        </text>
        <view class="form-card">
          <view class="form-item">
            <text class="form-label">
              Username
            </text>
            <input v-model="username" class="form-input" placeholder="Enter username">
          </view>
          <view class="form-item">
            <text class="form-label">
              Password
            </text>
            <input v-model="password" class="form-input" password placeholder="Enter password">
          </view>
        </view>
        <button
          class="login-btn"
          :disabled="loading"
          @click="handleDevLogin"
        >
          <text v-if="!loading">
            Sign In
          </text>
          <text v-else>
            Signing in...
          </text>
        </button>
        <!-- #endif -->
      </view>
    </view>
  </view>
</template>

<style lang="scss" scoped>
.login-page {
  min-height: 100vh;
  background: $app-bg;
  display: flex;
  align-items: center;
  justify-content: center;
}
.login-content {
  width: 100%;
  padding: 0 64rpx;
}
.login-header {
  display: flex;
  flex-direction: column;
  align-items: center;
  width: 100%;
}
.login-logo {
  width: 120rpx;
  height: 120rpx;
  display: flex;
  align-items: center;
  justify-content: center;
  background: $app-primary;
  color: $app-card;
  font-size: $app-font-2xl;
  font-weight: 700;
  border-radius: $app-r-xl;
  margin-bottom: 32rpx;
}
.login-title {
  font-size: $app-font-2xl;
  font-weight: 700;
  color: $app-text;
  margin-bottom: 12rpx;
}
.login-subtitle {
  font-size: $app-font-base;
  color: $app-text-sub;
  margin-bottom: 40rpx;
}
.form-card {
  width: 100%;
  background: $app-card;
  border-radius: $app-r-lg;
  padding: 24rpx;
  margin-bottom: 32rpx;
  border: 1rpx solid $app-border;
}
.form-item {
  padding: 12rpx 0;
}
.form-item:first-child {
  border-bottom: 1rpx solid $app-divider;
}
.form-label {
  font-size: $app-font-sm;
  color: $app-text-sub;
  margin-bottom: 8rpx;
  display: block;
}
.form-input {
  width: 100%;
  height: 72rpx;
  padding: 0;
  font-size: $app-font-base;
  color: $app-text;
}
.login-btn {
  width: 100%;
  height: 96rpx;
  display: flex;
  align-items: center;
  justify-content: center;
  background: $app-primary;
  color: $app-card;
  font-size: $app-font-lg;
  font-weight: 600;
  border-radius: $app-r-xl;
  border: none;
}
.login-btn[disabled] {
  opacity: 0.5;
}
</style>
