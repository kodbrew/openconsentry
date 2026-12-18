import { useCallback, useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, get, put } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import type { Content, Version } from '@/lib/types'
import type { Declaration } from '@/lib/placeholders'

export interface VersionData {
  version: Version
  contents: Content[]
}

export function useVersion(docId: string, n: number | undefined) {
  const api = useWsApi()
  return useQuery({
    queryKey: ['version', api.slug, docId, n],
    queryFn: () => get<VersionData>(api.path(`/documents/${docId}/versions/${n}`)),
    enabled: n !== undefined,
  })
}

/** True when the HTML has no visible text. */
export function isBlank(html: string) {
  return html.replace(/<[^>]*>/g, '').replace(/&nbsp;/g, ' ').trim() === '' && !/<(table|img)/i.test(html)
}

/** A language counts as written when it has a title or some text. */
export function hasContent(c: Content | undefined) {
  return !!c && (c.title.trim() !== '' || !isBlank(c.body_html))
}

export type SaveState =
  | { kind: 'saved'; at: string | null }
  | { kind: 'pending' }
  | { kind: 'saving' }
  | { kind: 'needsTitle'; language: string }
  | { kind: 'empty' }
  /** error is the server's answer, so a placeholder error can be shown at its variable. */
  | { kind: 'error'; message: string; error?: ApiError }
  | { kind: 'conflict' }

export interface DraftModel {
  ready: boolean
  error: unknown
  contents: Record<string, Content>
  summary: string
  /** The draft's variables; null when it has none. */
  placeholders: Declaration | null
  /** The revision of the last save, read at call time (for publishing right after a save). */
  getRevision: () => number
  state: SaveState
  dirty: boolean
  setSummary: (s: string) => void
  setPlaceholders: (d: Declaration | null) => void
  setTitle: (lang: string, title: string) => void
  setBody: (lang: string, html: string) => void
  startLanguage: (lang: string, from?: Content) => void
  removeLanguage: (lang: string) => void
  /** Saves now if there are changes. Resolves to false when the draft could not be saved. */
  flush: () => Promise<boolean>
  reload: () => Promise<void>
}

const AUTOSAVE_MS = 1200

/**
 * The editable state of a document's draft, saved automatically a moment after
 * the last change. The draft is kept here rather than in the editor so the
 * preview and comparison show unsaved text too.
 */
export function useDraft(docId: string, draft: Version | null): DraftModel {
  const api = useWsApi()
  const qc = useQueryClient()
  const q = useVersion(docId, draft?.number)
  const [contents, setContents] = useState<Record<string, Content>>({})
  const [summary, setSummaryState] = useState('')
  const [placeholders, setPlaceholdersState] = useState<Declaration | null>(null)
  const [revision, setRevision] = useState(0)
  const [loadedId, setLoadedId] = useState<string | null>(null)
  const [state, setState] = useState<SaveState>({ kind: 'saved', at: null })
  // Every edit bumps seq; a save that finishes with seq unchanged leaves nothing unsaved.
  const [seq, setSeq] = useState(0)
  const [savedSeq, setSavedSeq] = useState(0)
  const latest = useRef({ contents, summary, placeholders, revision, seq })
  latest.current = { contents, summary, placeholders, revision, seq }
  const inflight = useRef<Promise<boolean> | null>(null)

  const load = useCallback((d: VersionData) => {
    const m: Record<string, Content> = {}
    for (const c of d.contents) m[c.language] = c
    setContents(m)
    setSummaryState(d.version.change_summary)
    setPlaceholdersState(d.version.placeholders ?? null)
    setRevision(d.version.revision)
    setLoadedId(d.version.id)
    setSeq(0)
    setSavedSeq(0)
    setState({ kind: 'saved', at: null })
  }, [])

  useEffect(() => {
    // Load the draft once; later refetches must not overwrite text being typed.
    if (q.data && q.data.version.id !== loadedId) load(q.data)
  }, [q.data, loadedId, load])

  const dirty = seq !== savedSeq

  const edit = () => setSeq((n) => n + 1)
  const setSummary = (s: string) => {
    setSummaryState(s)
    edit()
  }
  const setPlaceholders = (d: Declaration | null) => {
    setPlaceholdersState(d && d.items.length > 0 ? d : null)
    latest.current.placeholders = d && d.items.length > 0 ? d : null
    edit()
  }
  const patchLang = (lang: string, p: Partial<Content>) => {
    setContents((m) => ({ ...m, [lang]: { ...(m[lang] ?? { language: lang, title: '', body_html: '' }), ...p, sha256: undefined } }))
    edit()
  }
  const removeLanguage = (lang: string) => {
    setContents((m) => {
      const n = { ...m }
      delete n[lang]
      return n
    })
    edit()
  }

  const save = useCallback(async (): Promise<boolean> => {
    if (!draft) return true
    const { contents: cs, summary: sm, placeholders: ph, revision: rev, seq: at } = latest.current
    const list = Object.values(cs).filter(hasContent)
    const untitled = list.find((c) => c.title.trim() === '')
    if (untitled) {
      setState({ kind: 'needsTitle', language: untitled.language })
      return false
    }
    if (list.length === 0) {
      setState({ kind: 'empty' })
      return false
    }
    setState({ kind: 'saving' })
    try {
      const res = await put<VersionData>(api.path(`/documents/${docId}/draft`), {
        revision: rev,
        change_summary: sm,
        contents: list.map((c) => ({ language: c.language, title: c.title, body_html: c.body_html })),
        // Always the whole declaration: an empty list removes the variables.
        placeholders: ph ?? { format_version: 1, items: [] },
      })
      setRevision(res.version.revision)
      latest.current.revision = res.version.revision
      setSavedSeq(at)
      setState({ kind: 'saved', at: new Date().toISOString() })
      qc.setQueryData(['version', api.slug, docId, draft.number], res)
      void qc.invalidateQueries({ queryKey: ['document', api.slug, docId] })
      return latest.current.seq === at
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.code === 'stale_revision') setState({ kind: 'conflict' })
      else setState({ kind: 'error', message: (e as Error).message, error: e instanceof ApiError ? e : undefined })
      return false
    }
  }, [api, docId, draft, qc])

  const runSave = useCallback(async (): Promise<boolean> => {
    // One save at a time; a change made during a save is saved right after it.
    while (inflight.current) await inflight.current
    const p = save()
    inflight.current = p
    try {
      return await p
    } finally {
      inflight.current = null
    }
  }, [save])

  // Autosave a moment after the last change.
  useEffect(() => {
    if (!dirty || state.kind === 'conflict') return
    setState((s) => (s.kind === 'saving' ? s : { kind: 'pending' }))
    const h = setTimeout(() => void runSave(), AUTOSAVE_MS)
    return () => clearTimeout(h)
  }, [seq, dirty])

  const savedSeqRef = useRef(savedSeq)
  savedSeqRef.current = savedSeq
  const flush = useCallback(async () => {
    if (latest.current.seq === savedSeqRef.current) return true
    return runSave()
  }, [runSave])

  const reload = useCallback(async () => {
    const r = await q.refetch()
    if (r.data) load(r.data)
  }, [q, load])

  return {
    ready: !!draft && loadedId === draft.id,
    error: q.error,
    contents,
    summary,
    placeholders,
    getRevision: () => latest.current.revision,
    state: dirty && state.kind === 'saved' ? { kind: 'pending' } : state,
    dirty,
    setSummary,
    setPlaceholders,
    setTitle: (lang, title) => patchLang(lang, { title }),
    setBody: (lang, body_html) => patchLang(lang, { body_html }),
    startLanguage: (lang, from) => patchLang(lang, { title: from?.title ?? '', body_html: from?.body_html ?? '' }),
    removeLanguage,
    flush,
    reload,
  }
}
