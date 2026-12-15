<script setup lang="ts">
definePageMeta({ layout: false, auth: 'guest' as const })
useHead({ title: 'Sign In' })

const router = useRouter()
const { login } = useAuthState()
const notify = useNotify()

const username = ref('')
const password = ref('')
const loading = ref(false)

async function handleLogin() {
  if (!username.value || !password.value) {
    notify.apiError(new Error('Enter username and password'))
    return
  }
  loading.value = true
  try {
    let sendPassword = password.value
    let encrypted = false
    try {
      const pubKey = await fetchPublicKey()
      sendPassword = await encryptPassword(pubKey, password.value)
      encrypted = true
    } catch {
      // fallback: send plain text if encryption not available
    }

    const resp = await Apis.aAuth
      .AdminAuth__signIn({
        data: { username: username.value, password: sendPassword, encrypted },
      })
      .send()
    login({
      token: resp.token,
      refreshToken: resp.refresh_token,
      userId: resp.id,
      user: { id: resp.id, username: username.value },
    })

    // fetch roles and full user info immediately
    try {
      const me = await Apis.aAuth
        .Auth__me({
          meta: { noMessage: () => true },
        })
        .send()
      login({
        token: resp.token,
        user: {
          id: me.id!,
          username: me.username!,
          name: me.name,
          store_id: me.store_id,
          store_ids: me.store_ids,
          stores: me.stores as { id: number; name: string }[],
        },
        roles: me.roles as unknown as { id: number; name: string; slug: string; permissions: { slug: string }[] }[],
      })
    } catch {
      notify.apiError(new Error('Failed to fetch user info; some features may be limited'))
    }

    router.push('/')
  } catch (err) {
    notify.apiError(err, 'Sign-in failed')
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="flex min-h-screen items-center justify-center bg-muted/30">
    <Card class="w-full max-w-sm">
      <CardHeader class="items-center text-center">
        <div
          class="mb-2 flex size-12 items-center justify-center rounded-xl bg-primary text-primary-foreground text-xl font-bold"
        >
          BT
        </div>
        <CardTitle>Store Management System</CardTitle>
        <CardDescription>Please sign in to continue</CardDescription>
      </CardHeader>
      <CardContent>
        <form class="space-y-4" @submit.prevent="handleLogin">
          <div class="space-y-2">
            <Label for="username">Username</Label>
            <Input id="username" v-model="username" placeholder="Enter username" />
          </div>
          <div class="space-y-2">
            <Label for="password">Password</Label>
            <Input id="password" v-model="password" type="password" placeholder="Enter password" />
          </div>
          <Button type="submit" class="w-full" :disabled="loading">
            {{ loading ? 'Signing in...' : 'Sign In' }}
          </Button>
        </form>
      </CardContent>
    </Card>
  </div>
</template>
