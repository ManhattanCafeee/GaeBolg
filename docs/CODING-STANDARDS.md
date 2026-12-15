# uni-app (web-repo-feat-manhattan-cafeee) Coding Standards Audit Report

> Based on a real-read analysis of all source files under `uniapp/web-repo-feat-manhattan-cafeee/`. Target platforms: WeChat Mini Program + H5.

---

## 1. Project Architecture Conventions

| Layer | Path | Convention |
|------|------|------|
| Entry | `src/main.ts` | `createSSRApp(App)` → `createPinia()` → `routeInterceptor.install()` → `{ app }` |
| Page routes | `pages.config.ts` | `defineUniPages({ pages: [...], globalStyle: {...}, tabBar: {...} })` |
| File routes | automatic | `@uni-helper/vite-plugin-uni-pages` generates them from the `pages/` directory structure |
| Layouts | `src/layouts/*.vue` | Pure `<slot/>` containers; layout names referenced in `definePage` / `pages.config.ts` |
| State | `src/stores/*.ts` | Pinia setup stores |
| Composables | `src/composables/*.ts` | Named `use*` |
| Constants | `src/constants/*.ts` | `Record<K, V>` or derived MAP/OPTIONS |
| API | `src/api/generated/` | Alova auto-generated → `Apis.aRoot*.Method__action()` |
| Route config | `src/router/config.ts` | `PP` path constant object + `TAB_PATHS` |
| Route guards | `src/router/interceptor.ts` | `uni.addInterceptor` on all navigation methods |
| Style tokens | `src/style/tokens.scss` | SCSS variables `$app-*` + mixins `app-*` |
| Global styles | `src/uni.scss` | uni-app built-in variables |
| Utility styles | `uno.config.ts` | UnoCSS presetUni + presetIcons(Carbon) |

---

## 2. TypeScript / Language Conventions

### 2.1 Config
- `tsconfig.json` extends `@vue/tsconfig/tsconfig.json`
- `compilerOptions.lib`: `["ESNext", "DOM", "DOM.Iterable"]`
- `compilerOptions.paths`: `@/*` → `./src/*`
- `vueCompilerOptions.plugins`: `["@uni-helper/uni-types/volar-plugin"]`
- TypeScript `~5.8.3`

### 2.2 Type Conventions
- **API types**: imported from `@/api/generated/globals` (`Root_*_out`, `Root_*_in`, `Db_*`)
- **Component props**: `defineProps<T>()` + `withDefaults(defineProps<{...}>(), {...})`
- **Component emits**: `defineEmits<T>()` (Vue 3.3+ shorthand syntax: `defineEmits<{ eventName: [payloadType] }>()`)
- **Local types**: `interface` defined at the top of the file; types shared across files are exported/imported from the source file
- **Type imports**: use `import type { ... }` to distinguish type imports
- **Record maps**: `Record<number, string>` / `Record<string, { label, variant }>`

### 2.3 Actual Type Patterns
```typescript
// Props — with defaults
const props = withDefaults(defineProps<{
  title?: string
  back?: boolean | 'auto'
  variant?: 'white' | 'gradient'
  fixed?: boolean
}>(), {
  back: 'auto',
  variant: 'white',
  fixed: true,
})

// Emits — Vue 3.3+ shorthand
const emit = defineEmits<{ close: [] }>()

// Component inline type export (for use by pages)
export type StatusVariant = 'default' | 'success' | 'warning' | 'info' | 'danger'
```

---

## 3. Vue SFC Structure Conventions

### 3.1 Tag Order
```
<script setup lang="ts"> → <template> → <style lang="scss" scoped>
```

### 3.2 `<script setup lang="ts">`
- **Always use `<script setup lang="ts">`** — no Options API, no variants other than `lang="ts"`
- Import order:
  1. Type imports (`import type { ... }`)
  2. API imports (`import Apis from '@/api/generated'`)
  3. Route imports (`import { PP } from '@/router/config'`)
  4. Store imports (`import { useAuthStore } from '@/stores/auth'`)
- Page meta: `definePage({ ... })` after `import`, before logic
- Reactive declarations: `ref<T>(...)` / `computed(() => ...)` / `reactive(...)`
- Functions: `function name() {}` (plain function declarations, not arrows)
- Lifecycle: `onShow(() => { ... })` / `onLoad((query) => { ... })`
- No manual imports: Vue API (`ref`, `computed`, `watch`, `onShow`, `onLoad`...), uni API (`uni.*`), Pinia API (`defineStore`, `storeToRefs`), utility functions (`@vueuse/core`) are all auto-imported

### 3.3 `<template>`
- The root element is usually `<AppNavbar title="..." />` + `<view class="page-name">`
- Components use PascalCase or kebab-case (auto-registration supports both)
- Conditional rendering: `v-if` / `v-else-if` / `v-else`
- List rendering: `v-for="item in items" :key="item.id"`
- Event binding: `@click="handler"` / `@click="emit('close')"`
- Dynamic classes: `:class="{ 'is-fixed': fixed }"` / `:class="['variant-' + variant]"`
- UnoCSS atomic classes: `class="px-[16rpx]"` / `class="text-[36rpx]"` / `class="flex gap-4"`
- Icon classes: `class="i-carbon-search"` — Carbon icon set (from `@iconify-json/carbon`)
- Slot detection: `v-if="$slots.footer"`
- Named slots: `<slot name="footer" />`

### 3.4 `<style lang="scss" scoped>`
- **Always** `lang="scss"` **and** `scoped`
- SCSS variables: `$app-primary`, `$app-card`, `$app-text`... (auto-injected, no import needed)
- Mixin usage: `@include app-card;` / `@include app-flex-center;` / `@include app-safe-bottom;`
- Units: `rpx` (responsive pixel) is the primary unit; `px` is used occasionally for fine lines; `%` / `vh` for layout
- Class naming: kebab-case (`.order-card`, `.status-badge`, `.sheet-header`)
- BEM variants: `.app-navbar.variant-white` / `.app-navbar.is-fixed`
- Selectors: class selectors are the primary choice; element/descendant selectors are rarely used
- Nesting: at most 2-3 levels
- Mixing UnoCSS atomic classes with scoped SCSS: atomic classes for layout/spacing, scoped SCSS for component-specific styles

---

## 4. Page Coding Conventions

### 4.1 File Structure
```
src/pages/staff/orders.vue
```
- The path corresponds to `pages/staff/orders`
- One `.vue` file per page
- `definePage()` is called in `<script setup>`

### 4.2 Data Fetching Patterns
```typescript
// Manual pagination (most common)
const items = ref<T[]>([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)

async function fetchOrders(reset = false) {
  if (loading.value) return
  if (reset) { page.value = 1 }
  else { page.value++ }
  loading.value = true
  try {
    const resp = await Apis.aRootStaff.StaffPosOrder__list({ params: { page: page.value, size: 20 } })
    items.value = reset ? resp?.content || [] : [...items.value, ...(resp?.content || [])]
    total.value = resp?.total || 0
  } catch (e: any) {
    uni.showToast({ title: e?.message || 'Load failed', icon: 'none' })
  } finally {
    loading.value = false
  }
}

onShow(() => { fetchOrders(true) })
```

### 4.3 Loading / Empty / Error States
```
Loading (skeleton screens):
  <view v-if="loading && items.length === 0">
    <SkeletonCard v-for="i in 5" :key="i" :lines="2" />
  </view>

Empty data:
  <EmptyState v-else-if="items.length === 0"
    icon="i-carbon-document" text="No orders yet" />

End of list:
  <view v-if="items.length >= total && total > 0" class="load-more-end">
    <text>— Showing all {{ total }} items —</text>
  </view>

Error:
  In the catch block: uni.showToast({ title: '...', icon: 'none' })
```

### 4.4 Loading More Data
```html
<view v-if="items.length < total" class="load-more" @click="fetchOrders()">
  <text>Load more</text>
</view>
```

### 4.5 Navigation
```typescript
// Page navigation — use PP constants
uni.navigateTo({ url: `${PP.staff.orderDetail}?id=${orderId}` })

// Tab switching
uni.switchTab({ url: PP.staff.index })

// Redirect
uni.reLaunch({ url: '/pages/login/index' })
```

---

## 5. Component Coding Conventions

### 5.1 Auto-registration
- `@uni-helper/vite-plugin-uni-components` automatically scans `src/components/` and generates `components.d.ts`
- Used directly in templates, no import needed
- Registration names: base name + directory prefix (e.g. `AppNavbar` + `StaffAppNavbar`)

### 5.2 Definition Conventions
```typescript
<script setup lang="ts">
// Props — generic types + withDefaults
const props = withDefaults(defineProps<{
  title?: string
  show?: boolean
}>(), {
  show: false,
})

// Emits — Vue 3.3+ shorthand
const emit = defineEmits<{ close: [] }>()

// Computed property
const showBack = computed(() => { ... })

// Plain function declaration
function handleBack() { ... }
</script>
```

### 5.3 Slots
```html
<!-- Default slot -->
<slot />

<!-- Named slot -->
<slot name="footer" />

<!-- Conditional slot rendering -->
<view v-if="$slots.footer" class="sheet-footer">
  <slot name="footer" />
</view>

<!-- Slot fallback -->
<slot name="right" />
```

### 5.4 Conditional Compilation
```typescript
// #ifdef H5
  ...web-only code...
// #endif

// #ifdef MP-WEIXIN
  ...miniprogram-only code...
// #endif
```
Used for platform differences (e.g. sign-in flow, WeChat Pay vs browser simulation).

---

## 6. Store (Pinia) Coding Conventions

### 6.1 Definition Style
```typescript
import { defineStore } from 'pinia'

export const useAuthStore = defineStore('auth', () => {
  // setup store pattern (Composition API style)
  const state = ref<T | null>(initialValue)
  const computed1 = computed(() => ...)
  function action1() { ... }
  return { state, computed1, action1 }
})
```

### 6.2 Persistence
- Manual read/write via `uni.getStorageSync('key')` / `uni.setStorageSync('key', JSON.stringify(data))`
- No third-party persistence plugin
- The `readPersisted()` factory encapsulates the read logic, handling `try/catch` and empty values

### 6.3 Naming Conventions
- Store files: feature name (`auth.ts`, `user.ts`)
- Store exports: `useXxxStore`
- State fields: camelCase (`isLoggedIn`, `tokenValue`)
- Methods: verb-first (`setState`, `fetchMe`, `logout`)

---

## 7. Composable Coding Conventions

### 7.1 Naming & Exports
```typescript
// usePagination.ts
export function usePagination<T>(fetchFn: (page: number, size: number) => Promise<{ content: T[], total: number }>) {
  // ...
  return { page, size, total, items, loading, finished, fetchList, refresh, loadMore }
}
```
- File name = function name (`usePagination.ts` → `usePagination()`)
- No default exports
- Generics used for type safety

### 7.2 Return Style
- Return a plain object `{ ref1, ref2, fn1, fn2 }` (reactivity is preserved when not destructured)

---

## 8. Routing Conventions

### 8.1 Path Constants
```typescript
// src/router/config.ts
export const PP = {
  login: '/pages/login/index' as const,
  staff: {
    index: '/pages/staff/index' as const,
    profile: '/pages/staff/profile' as const,
    // ...
  },
} as const

export const LoginPath = PP.login

export const TAB_PATHS: string[] = [PP.staff.index, PP.staff.profile]
```

### 8.2 Route Guards
```typescript
// src/router/interceptor.ts
export const routeInterceptor = {
  install() {
    uni.addInterceptor('navigateTo', { invoke })
    uni.addInterceptor('redirectTo', { invoke })
    uni.addInterceptor('reLaunch', { invoke })
    uni.addInterceptor('switchTab', { invoke })
  },
}
// invoke: not signed in → login; signed in on the login page → staff/index
```

### 8.3 Page Route Definitions
```typescript
// pages.config.ts
export default defineUniPages({
  pages: [
    {
      path: 'pages/staff/orders',
      layout: 'staff',
      style: { navigationBarTitleText: 'Orders' },
    },
  ],
  // ...
})
```

---

## 9. API Call Conventions

### 9.1 Client Initialization
```typescript
// src/api/generated/index.ts
import { createAlova } from 'alova'
import adapterUniapp from '@alova/adapter-uniapp'

export const alovaInstance = createAlova({
  baseURL: 'http://localhost:8000',
  adapter: adapterUniapp,
  beforeRequest: (method) => {
    // Inject Bearer token + X-User-ID request headers
  },
  responded: {
    onSuccess: (response) => {
      // Extract { code, data, message }; throw ApiError when code !== '0'
    },
    onError: (error) => {
      // 401 → tryRefreshToken → retry / redirect to sign-in
    },
  },
})
```

### 9.2 Invocation Style
```typescript
// In a page
import Apis from '@/api/generated'

const resp = await Apis.aRootStaff.StaffPosOrder__list({
  params: { page: 1, size: 20, keyword: '...' }
})
// resp is already unwrapped — it is the business data directly
```

### 9.3 Module Naming
`Apis.a<Module>.<Controller>__<action>`, for example:
- `Apis.aAuth.Auth__me`
- `Apis.aRootStaff.StaffPosOrder__list`
- `Apis.aRootSpu.Spu__list`
- `Apis.aRootSku.Sku__list`

### 9.4 Code Generation
```bash
pnpm gen:api
# Runs alova gen -f, generating from backend/docs/swagger.json
# After generation, restore index.ts.handwritten → index.ts
```

---

## 10. Styling Conventions

### 10.1 Design Tokens (SCSS)
```scss
// src/style/tokens.scss — globally auto-injected (vite.config.ts css.preprocessorOptions.scss.additionalData)
$app-primary: #1a1a1a;   $app-bg: #fafafa;          $app-card: #ffffff;
$app-border: #e4e4e4;    $app-divider: #ededed;      $app-text: #0a0a0a;
$app-text-sub: #555555;  $app-text-hint: #8a8a8a;    $app-placeholder: #c8c8c8;
$app-success: #1a1a1a;   $app-warning: #b8860b;       $app-danger: #8b2c2c;
$app-info: #8a8a8a;

// Border radius
$app-r-xs: 4rpx;  $app-r-sm: 8rpx;   $app-r-md: 12rpx;
$app-r-lg: 18rpx; $app-r-xl: 24rpx;  $app-r-2xl: 40rpx;  $app-r-full: 9999rpx;

// Spacing
$app-space-xs: 8rpx;  $app-space-sm: 16rpx;  $app-space-md: 24rpx;
$app-space-lg: 32rpx; $app-space-xl: 48rpx;

// Font sizes
$app-font-xs: 20rpx;  $app-font-sm: 24rpx;  $app-font-base: 28rpx;
$app-font-md: 30rpx;  $app-font-lg: 34rpx;  $app-font-xl: 40rpx;  $app-font-2xl: 48rpx;

// Overlay
$app-overlay: rgba(0, 0, 0, 0.4);
```

### 10.2 Mixins
```scss
@mixin app-card { background: $app-card; border: 1px solid $app-border; border-radius: $app-r-lg; }
@mixin app-safe-top { height: env(safe-area-inset-top); min-height: 44rpx; }
@mixin app-safe-bottom { padding-bottom: max(env(safe-area-inset-bottom), 20rpx); }
@mixin app-flex-center { display: flex; align-items: center; justify-content: center; }
@mixin app-flex-between { display: flex; align-items: center; justify-content: space-between; }
```

### 10.3 UnoCSS Atomic Classes
```scss
// Colors
text-app-text       text-app-text-sub    text-app-text-hint
bg-app-bg           bg-app-card          bg-app-primary
border-app-border

// Spacing
p-[16rpx]  px-[24rpx]  py-[12rpx]  m-[8rpx]  gap-[12rpx]

// Typography
text-[28rpx]  text-[36rpx]  font-semibold  text-center

// Layout
flex  flex-col  items-center  justify-between  text-center

// Icons (Carbon)
i-carbon-search  i-carbon-close  i-carbon-add  i-carbon-document
```

### 10.4 When to Use UnoCSS vs SCSS
| Use case | UnoCSS atomic classes | Scoped SCSS |
|------|:---:|:---:|
| One-off spacing/colors | ✅ | — |
| Component-level layout structure | — | ✅ |
| Complex selectors / pseudo-classes / animations | — | ✅ |
| Dynamic styles (`:style`) | — | ✅ |
| Reusable patterns (card, navbar) | — | ✅ (mixin) |

---

## 11. Editor / Formatting Conventions

### 11.1 EditorConfig
```ini
[*]
charset = utf-8
indent_style = space
indent_size = 2
end_of_line = lf
insert_final_newline = true
trim_trailing_whitespace = true
```

### 11.2 ESLint
- Config: `@uni-helper/eslint-config` + `unocss: true`
- Ignore: `src/api/generated/**` (auto-generated code)
- Overrides:
  - `unused-imports/no-unused-vars: off`
  - `vue/valid-template-root: off`
- VSCode: `source.fixAll.eslint` on save; Prettier **disabled**
- pre-commit: `lint-staged` → `eslint --fix`

### 11.3 Formatting Summary
- **Indentation**: 2 spaces
- **Quotes**: single quotes (inferred from ESLint rules)
- **Semicolons**: none (inferred from ESLint rules)
- **Trailing commas**: yes (inferred from ESLint rules)
- **Line width**: no hard limit (long UnoCSS class names are common)

---

## 12. Naming Conventions Summary

| Type | Convention | Example |
|------|------|------|
| Page files | kebab-case | `order-detail.vue` |
| Component files | PascalCase | `AppNavbar.vue`, `SkeletonCard.vue` |
| Layout files | kebab-case | `staff.vue`, `home.vue` |
| Store files | feature name (camelCase) | `auth.ts`, `user.ts` |
| Store exports | `useXxxStore` | `useAuthStore`, `useUserStore` |
| Composable files | `useXxx` | `usePagination.ts` |
| Composable exports | `useXxx` | `usePagination()`, `useOssUpload()` |
| Constant files | feature name | `status.ts` |
| Constant exports | `UPPER_SNAKE_CASE` | `LOGIN_PAGE_TITLE` |
| Route constants | `PP.xxx` | `PP.staff.profile` |
| CSS classes | kebab-case | `.profile-card`, `.sheet-header` |
| SCSS variables | `$app-*` | `$app-primary` |
| SCSS mixins | `app-*` | `app-card`, `app-flex-center` |
| Functions/methods | camelCase | `fetchProfile`, `handleBack` |
| Reactive state | camelCase | `items`, `loading`, `isLoggedIn` |
| Event names | kebab-case | `@close` |

---

## 13. Special Conventions

### 13.1 Platform Conditional Compilation
```typescript
// #ifdef H5
// #ifdef MP-WEIXIN
// #endif
```
Use only when the two platforms differ significantly in behavior (e.g. WeChat sign-in, payments).

### 13.2 Auto-import List
The following do not need a manual `import`:
- **Vue**: `ref`, `computed`, `watch`, `reactive`, `onMounted`, `onShow`, `onLoad`, `onUnload`, `nextTick`, `toRefs`
- **uni-app**: `uni.*` global API
- **Pinia**: `defineStore`, `storeToRefs`
- **VueUse**: all exports of `@vueuse/core`
- **Composables**: `src/composables/*`
- **Stores**: `src/stores/*`
- **Utils**: `src/utils/*`
- **Components**: `src/components/**/*.vue` (via `components.d.ts`)

### 13.3 Content Requiring Manual Import
- API client: `import Apis from '@/api/generated'`
- API types: `import type { Root_* } from '@/api/generated/globals'`
- Route config: `import { PP } from '@/router/config'`
- Component types: `import type { StatusVariant } from '@/components/staff/StatusBadge.vue'`

### 13.4 Key Anti-patterns (Forbidden)
- ❌ Using the Options API in templates (`data()`, `methods: {}`)
- ❌ Using `lang="js"` or a bare `<script setup>`
- ❌ Omitting `scoped` in `<style>` (unless global styles)
- ❌ Hard-coding route path strings
- ❌ Fetching Tab page data in `onMounted` (use `onShow`)
- ❌ Ignoring error handling in `catch` blocks

---

## 14. Testing Conventions

- Framework: Vitest
- Environment: `vitest-environment-uniapp` (mocks the uni-app runtime)
- Platform: `mp-weixin`
- Test files: `test/*.test.ts`
- Test structure: `describe` / `it` + `beforeAll`
- Page tests: DOM assertions via `program.currentPage()` + `page.$()`
- Current test coverage: very low (1 example test)
