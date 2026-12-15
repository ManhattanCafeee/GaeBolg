export function useExportFile() {
  const authState = useAuthState()

  async function exportFile(url: string, params: QueryParams, filename: string): Promise<string | null> {
    const query = new URLSearchParams()
    for (const [k, v] of Object.entries(params)) {
      if (v !== undefined && v !== null && v !== '') query.set(k, String(v))
    }
    const token = authState.state()?.token
    const resp = await fetch(`${url}?${query}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    })
    if (!resp.ok) {
      return `Export failed (HTTP ${resp.status})`
    }
    const blob = await resp.blob()
    downloadBlob(blob, filename)
    return null
  }

  return { exportFile }
}
