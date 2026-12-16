import { useEffect, useState, type ReactNode } from 'react'
import { post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { useI18n } from '@/i18n'
import { useWorkspace } from '@/lib/session'
import type { ThemeMode } from '@/lib/theme'
import { Segmented, Skeleton } from '@/components/ui/misc'
import { GatePreview } from '@/components/gate-preview'

type Frame = 'gate' | 'page'

/**
 * The text as a customer will see it: inside the SDK's consent box, or as a
 * plain page. Draft text is cleaned by the server first, exactly as it will be
 * stored, so what you see here is what gets published.
 */
export function CustomerPreview({
  title,
  html,
  language,
  version,
  previous,
  optional,
  sanitize,
  controls,
}: {
  title: string
  html: string
  language: string
  version: number
  /** The version in effect now, if any: customers who accepted it see an "updated" line. */
  previous: number | null
  optional: boolean
  /** Run the draft HTML through the server's cleaner. */
  sanitize: boolean
  /** Shown at the start of the toolbar row (the language tabs). */
  controls?: ReactNode
}) {
  const { t } = useI18n()
  const api = useWsApi()
  const { ws } = useWorkspace()
  const [frame, setFrame] = useState<Frame>('gate')
  const [mode, setMode] = useState<ThemeMode>('light')
  const [clean, setClean] = useState<string | null>(sanitize ? null : html)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!sanitize) {
      setClean(html)
      setFailed(false)
      return
    }
    let live = true
    const h = setTimeout(() => {
      // Only the server's cleaned HTML is ever rendered: if cleaning fails,
      // the preview says so instead of showing the raw draft.
      post<{ body_html: string }>(api.path('/preview'), { body_html: html })
        .then((r) => {
          if (!live) return
          setClean(r.body_html)
          setFailed(false)
        })
        .catch(() => {
          if (!live) return
          setClean(null)
          setFailed(true)
        })
    }, clean === null ? 0 : 250)
    return () => {
      live = false
      clearTimeout(h)
    }
  }, [html, sanitize, api.slug])

  const body = clean ?? ''
  const waiting = clean === null && !failed
  const failure = <p className="text-[14px] text-rose">{t('doc.previewFailed')}</p>

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        {controls}
        <span className="flex flex-wrap items-center gap-2">
          {frame === 'gate' && (
            <Segmented
              value={mode}
              onChange={setMode}
              options={[
                { value: 'light', label: t('appearance.light') },
                { value: 'dark', label: t('appearance.dark') },
              ]}
            />
          )}
          <Segmented
            value={frame}
            onChange={setFrame}
            options={[
              { value: 'gate', label: t('doc.previewGate') },
              { value: 'page', label: t('doc.previewPage') },
            ]}
          />
        </span>
      </div>
      <p className="text-[12.5px] text-muted">{frame === 'gate' ? t('doc.previewGateHint') : t('doc.previewPageHint')}</p>

      <div className="rounded-lg border border-dashed border-rule-strong bg-wash/50 px-3 py-8 sm:px-8">
        {frame === 'gate' ? (
          <div className="mx-auto max-w-[26rem]">
            {failed ? (
              failure
            ) : waiting ? (
              <Skeleton className="h-[560px]" />
            ) : (
              <GatePreview
                appearance={ws.appearance}
                mode={mode}
                lang={language === 'tr' ? 'tr' : 'en'}
                docs={[{ title: title || t('doc.untitled'), version, previous, optional, html: body }]}
                requireScroll={false}
                startOpen={0}
                height={560}
                label={t('doc.previewGate')}
              />
            )}
          </div>
        ) : (
          <article lang={language} className="mx-auto max-w-[46rem] rounded-lg border border-rule bg-sheet px-6 py-8 sm:px-12 sm:py-12">
            <h1 className="mb-6 font-serif text-[28px] leading-tight font-semibold">{title || t('doc.untitled')}</h1>
            {failed ? (
              failure
            ) : waiting ? (
              <Skeleton className="h-64" />
            ) : body ? (
              <div className="legal" dangerouslySetInnerHTML={{ __html: body }} />
            ) : (
              <p className="text-muted">{t('doc.emptyBody')}</p>
            )}
          </article>
        )}
      </div>
    </div>
  )
}
