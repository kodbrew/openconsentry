import { useQuery } from '@tanstack/react-query'
import { get, setCsrf } from './api'
import type { Me, Mode, Role, Workspace } from './types'
import { createContext, useContext } from 'react'

export function useMe() {
  return useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      const me = await get<Me>('/api/me')
      setCsrf(me.csrf_token)
      return me
    },
    retry: false,
    staleTime: 60_000,
  })
}

export interface WorkspaceCtx {
  ws: Workspace
  role: Role
  mode: Mode
  setMode: (m: Mode) => void
  base: string
}

export const WorkspaceContext = createContext<WorkspaceCtx | null>(null)

export function useWorkspace() {
  const v = useContext(WorkspaceContext)
  if (!v) throw new Error('workspace context missing')
  return v
}

const rank: Record<Role, number> = { viewer: 1, editor: 2, publisher: 3, admin: 4 }
export function can(role: Role, need: Role) {
  return rank[role] >= rank[need]
}
