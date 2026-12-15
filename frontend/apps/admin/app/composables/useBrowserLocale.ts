export function useBrowserLocale() {
  return computed(() => {
    if (import.meta.server) return 'en-US'
    const lang = navigator.language || 'en-US'
    if (!lang.includes('-')) return `${lang}-${lang.toUpperCase()}`
    return lang
  })
}
