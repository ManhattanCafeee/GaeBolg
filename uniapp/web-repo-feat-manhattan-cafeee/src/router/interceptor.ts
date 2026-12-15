import { useAuthStore } from '@/stores/auth'
import { LoginPath } from './config'

export const routeInterceptor = {
  install() {
    uni.addInterceptor('navigateTo', { invoke })
    uni.addInterceptor('redirectTo', { invoke })
    uni.addInterceptor('reLaunch', { invoke })
    uni.addInterceptor('switchTab', { invoke })
  },
}

function invoke({ url }: { url: string }) {
  const path = url?.split('?')[0] ?? ''

  const authStore = useAuthStore()
  if (authStore.isLoggedIn) {
    if (path === LoginPath) {
      uni.reLaunch({ url: '/pages/staff/index' })
      return false
    }
    return true
  }

  if (path !== LoginPath) {
    uni.reLaunch({ url: `${LoginPath}?redirect=${encodeURIComponent(url)}` })
    return false
  }

  return true
}
