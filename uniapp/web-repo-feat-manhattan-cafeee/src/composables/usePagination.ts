export function usePagination<T>(fetchFn: (page: number, size: number) => Promise<{ content?: T[], total?: number, page?: number }>) {
  const page = ref(1)
  const size = ref(20)
  const total = ref(0)
  const items = ref<T[]>([]) as Ref<T[]>
  const loading = ref(false)
  const loadingMore = ref(false)
  const error = ref(false)
  const finished = computed(() => items.value.length >= total.value)
  const hasMore = computed(() => items.value.length < total.value)

  let pending: Promise<void> | null = null

  async function fetchList(reset = false) {
    if (pending) {
      if (reset) {
        // A new reset request arrived while one is in flight: wait for it to finish, then rerun so the latest selection wins
        await pending.catch(() => {})
        return fetchList(true)
      }
      return
    }

    pending = (async () => {
      if (reset) {
        page.value = 1
        loading.value = true
      }
      else {
        if (finished.value)
          return
        page.value++
        loadingMore.value = true
      }
      try {
        error.value = false
        const result = await fetchFn(page.value, size.value)
        const content = (result.content || []) as T[]
        if (reset || page.value === 1) {
          items.value = content
        }
        else {
          items.value = [...items.value, ...content]
        }
        total.value = result.total || 0
      }
      catch {
        error.value = true
      }
      finally {
        loading.value = false
        loadingMore.value = false
      }
    })()
    try {
      await pending
    }
    finally {
      pending = null
    }
  }

  async function refresh() {
    await fetchList(true)
  }

  async function loadMore() {
    await fetchList(false)
  }

  return { items, total, loading, loadingMore, finished, hasMore, error, fetchList, refresh, loadMore }
}
