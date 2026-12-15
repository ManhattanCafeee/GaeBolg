const [_, sitemapRoutes] = ((): [boolean, string[]] => {
  const enabled = process.env.ENABLE_SEO === 'true' ? true : false
  return [enabled, enabled ? ['/sitemap.xml'] : []]
})()

// https://nuxt.com/docs/api/configuration/nuxt-config
export default defineNuxtConfig({
  srcDir: 'app/',
  compatibilityDate: '2025-07-15',
  devtools: { enabled: true },

  runtimeConfig: {
    public: {
      // Leave empty = same-origin relative path (dev Vite proxy / production Nginx proxy /root/api);
      // for cross-origin deployment, set the backend origin (no trailing slash), or override with NUXT_PUBLIC_API_BASE at build time.
      // Applies to all alova requests and the sign-in public-key request.
      apiBase: '',
    },
  },
  modules: [
    '@ws-hmeqo/nuxt-infra',
    '@ws-hmeqo/tailwindcss',
    '@ws-hmeqo/shadcn',
    '@ws-hmeqo/alova',
    // '@ws-hmeqo/pwa',
    '@ws/apisdk',
    // '@nuxt/fonts',
  ],
  shadcn: {
    prefix: '',
  },
  components: [{ path: '~/components', pathPrefix: false }],
  imports: {
    // dirs: ['~/stores'],
    // imports: [{ from: '~/lib/router', name: 'getLoginUrl' }],
  },
  app: {
    // layoutTransition: { name: 'fade', mode: 'out-in' },
    // pageTransition: { name: 'fade', mode: 'out-in' },
    buildAssetsDir: 'static',
    rootAttrs: {
      id: 'root',
    },
    head: {
      link: [{ rel: 'icon', type: 'image/x-icon', href: '/favicon.ico' }],
    },
  },
  css: ['~/assets/css/tailwind.css', '~/assets/css/utilities.css', '~/assets/css/transition.css'],
  routeRules: {
    '/**': {
      ssr: false,
      prerender: true,
    },
    '/supplier-portal/sales': { redirect: '/supplier-portal' },
    '/supplier-portal/statements': { redirect: '/supplier-portal' },
    '/supplier-portal/statements/**': { redirect: '/supplier-portal' },
  },

  colorMode: {
    preference: 'system',
  },
  //csurf: {
  //https: false,
  //cookieKey: "csrftoken",
  // headerName: "X-Csrftoken",
  //methodsToProtect: [],
  //},

  //site: {
  //url: "https://example.com",
  //indexable: seoEnabled,
  //},
  //seo: {
  //meta: {
  //description: "",
  //},
  //},
  // sitemap: {
  // enabled: seoEnabled,
  //},
  // pwa: {
  //   manifest: {
  //     name: 'App',
  //     short_name: 'App',
  //     theme_color: '#0a0a0a',
  //     description: 'App'
  //   }
  // },

  nitro: {
    compressPublicAssets: true,
    prerender: {
      routes: ['/', '/login', ...sitemapRoutes],
      // routes: ['/', '/login', ]
    },
  },
  vite: {
    resolve: {
      alias: [
        { find: /^dayjs$/, replacement: 'dayjs/esm/index.js' },
        { find: /^dayjs\/plugin\/(.+)$/, replacement: 'dayjs/esm/plugin/$1/index.js' },
        { find: /^dayjs\/locale\/(.+)$/, replacement: 'dayjs/esm/locale/$1.js' },
      ],
      dedupe: ['alova'],
    },
    server: {
      proxy: {
        '/root/api': {
          target: 'http://localhost:8000',
          changeOrigin: true,
        },
        '/staff/api': {
          target: 'http://localhost:8000',
          changeOrigin: true,
        },
      },
    },
    build: {
      target: 'es2020',
      terserOptions: {
        compress: {
          drop_console: true,
        },
      },
    },
  },

  typescript: {
    tsConfig: {
      compilerOptions: {
        // experimentalDecorators: true,
        // emitDecoratorMetadata: true
      },
    },
  },
})
