import { useWorkspace } from './session'

/** Panel API helpers for the current workspace. */
export function useWsApi() {
  const { ws, mode } = useWorkspace()
  const root = `/api/w/${encodeURIComponent(ws.slug)}`
  return {
    slug: ws.slug,
    mode,
    path: (p: string) => root + p,
    /** Adds the current mode to a query string. */
    withMode: (p: string, params: Record<string, string | undefined> = {}) => {
      const q = new URLSearchParams({ mode })
      for (const [k, v] of Object.entries(params)) if (v) q.set(k, v)
      return `${root}${p}?${q}`
    },
  }
}
