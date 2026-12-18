import { useWorkspace } from './session'

/** Panel API helpers for the current workspace. */
export function useWsApi() {
  const { ws, mode } = useWorkspace()
  const root = `/api/v1/workspaces/${encodeURIComponent(ws.slug)}`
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

/**
 * placeholderData for lists whose filters change: keeps showing the last
 * result while the new one loads, but never carries rows over to another
 * workspace or between live and test. Query keys start with [name, slug, mode].
 */
export function keepWhileFiltering<T>(slug: string, mode: string) {
  return (prev: T | undefined, prevQuery?: { queryKey: readonly unknown[] }) =>
    prevQuery && prevQuery.queryKey[1] === slug && prevQuery.queryKey[2] === mode ? prev : undefined
}
