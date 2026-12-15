import type { ModuleOptions as NaiveUiModuleOptions } from '@bg-dev/nuxt-naiveui'
import { addComponentsDir, addImportsDir, addPlugin, createResolver, defineNuxtModule } from '@nuxt/kit'
import { defu } from 'defu'
import modern from './themes/modern'

export default defineNuxtModule({
  meta: {
    name: '@ws-hmeqo/naive-ui',
  },

  moduleDependencies: (nuxt) => ({
    '@bg-dev/nuxt-naiveui': {
      defaults: <Partial<NaiveUiModuleOptions>>{
        colorModePreferenceCookieName: 'color-mode',
        // @ts-expect-error unknown type
        colorModePreference: nuxt.options.naiveui?.colorModePreference || nuxt.options.colorMode.preference,
        // @ts-expect-error unknown type
        themeConfig: defu(nuxt.options.naiveui?.themeConfig || modern, { shared: { common: { fontFamily: '' } } }),
      },
    },
  }),

  async setup(_options, _nuxt) {
    const resolver = createResolver(import.meta.url)

    // Add components
    addComponentsDir({
      path: resolver.resolve('./components'),
    })

    addPlugin(resolver.resolve('./plugins/colorMode.ts'))

    // Add composables
    addImportsDir(resolver.resolve('./composables'))

    // Add utils
    addImportsDir(resolver.resolve('./utils'))

    // Add stores
    addImportsDir(resolver.resolve('./stores'))
  },
})
