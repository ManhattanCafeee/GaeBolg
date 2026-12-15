import { createResolver, defineNuxtModule } from '@nuxt/kit'

export default defineNuxtModule({
  meta: {
    name: '@ws-hmeqo/unocss',
  },

  moduleDependencies: {
    '@unocss/nuxt': {},
  },

  async setup(_options, _nuxt) {
    const _resolver = createResolver(import.meta.url)
  },
})
