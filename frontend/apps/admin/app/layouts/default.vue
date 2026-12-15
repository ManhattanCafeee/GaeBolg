<script setup lang="ts">
import { SidebarProvider, SidebarInset } from '@/components/ui/sidebar'

const router = useRouter()
const { logout } = useAuthState()

async function handleLogout() {
  try {
    await Apis.aAuth.AdminAuth__logout({ data: {} }).send()
  } catch {
    /* pass */
  }
  logout()
  router.push('/login')
}
</script>

<template>
  <SidebarProvider>
    <AppSidebar @logout="handleLogout" />
    <SidebarInset class="max-h-screen">
      <AppTopbar @logout="handleLogout" />
      <AppBreadcrumb />
      <div class="flex-1 overflow-auto p-6">
        <NuxtErrorBoundary>
          <slot />
          <template #error="{ error, clearError }">
            <div class="flex flex-col items-center justify-center h-64 space-y-3">
              <p class="text-destructive font-medium">Failed to load page</p>
              <p class="text-sm text-muted-foreground">{{ error?.message || 'Unknown error' }}</p>
              <Button variant="outline" size="sm" @click="clearError()">Retry</Button>
            </div>
          </template>
        </NuxtErrorBoundary>
      </div>
      <AppFooter />
    </SidebarInset>
  </SidebarProvider>
</template>
