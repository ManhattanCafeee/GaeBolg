import { addImports, addImportsDir, addPlugin, createResolver, defineNuxtModule } from '@nuxt/kit'
// import { defu } from 'defu'

export default defineNuxtModule({
  meta: {
    name: '@ws/apisdk',
  },

  moduleDependencies: {
    'nuxt-csurf': {},
  },

  hooks: {
    'prepare:types': ({ references }) => {
      references.push({
        types: '@ws/apisdk/types',
      })
    },
  },

  async setup(_options, _nuxt) {
    const resolver = createResolver(import.meta.url)

    // Point the alova baseURL and public-key requests to runtimeConfig.public.apiBase
    addPlugin({
      src: resolver.resolve('./runtime/apiBase'),
      mode: 'client',
    })

    // nuxt.options.csurf = defu(nuxt.options.csurf, {
    //   https: false,
    //   cookieKey: 'csrftoken',
    //   headerName: 'X-Csrftoken',
    //   methodsToProtect: [],
    // })

    addImports([
      { from: resolver.resolve('./lib/api'), name: 'default', as: 'Apis' },
      { from: resolver.resolve('./lib/api'), name: 'alovaInstance' },
      { from: resolver.resolve('./lib/api'), name: 'eventSystem' },
    ])

    addImportsDir([
      resolver.resolve('./lib/domain/models'),
      resolver.resolve('./lib/domain/choices'),
      resolver.resolve('./composables'),
      resolver.resolve('./stores'),
      resolver.resolve('./utils'),
    ])
  },
})
