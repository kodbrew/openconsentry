import { useEffect, useState, type ReactNode } from 'react'
import { post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { useI18n } from '@/i18n'
import { Segmented, Skeleton } from '@/components/ui/misc'

// The words the ready-made consent box of the React SDK shows (sdk/js/react/src/ConsentGate.tsx),
// in the language of the text, not of the panel. Keep in step with the SDK labels.
const gateLabels = {
  tr: {
    title: 'Devam etmeden önce',
    intro: 'Lütfen aşağıdakileri okuyup onaylayın.',
    updated: (from: number, to: number) => `Güncellendi: ${from}. sürümü onaylamıştınız, bu ${to}. sürüm.`,
    agree: 'Okudum, onaylıyorum',
    optional: 'İsteğe bağlı',
    submit: 'Devam et',
    scrollHint: 'Onaylamak için sonuna kadar kaydırın.',
  },
  en: {
    title: 'Before you continue',
    intro: 'Please read and accept the following.',
    updated: (from: number, to: number) => `Updated: you accepted version ${from}, this is version ${to}.`,
    agree: 'I have read and accept this',
    optional: 'Optional',
    submit: 'Continue',
    scrollHint: 'Scroll to the end to accept.',
  },
}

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
  const [frame, setFrame] = useState<Frame>('gate')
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

  const L = gateLabels[language === 'tr' ? 'tr' : 'en']
  const body = clean ?? ''
  const waiting = clean === null && !failed
  const failure = <p className="text-[14px] text-rose">{t('doc.previewFailed')}</p>

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        {controls}
        <Segmented
          value={frame}
          onChange={setFrame}
          options={[
            { value: 'gate', label: t('doc.previewGate') },
            { value: 'page', label: t('doc.previewPage') },
          ]}
        />
      </div>
      <p className="text-[12.5px] text-muted">{frame === 'gate' ? t('doc.previewGateHint') : t('doc.previewPageHint')}</p>

      <div className="rounded-lg border border-dashed border-rule-strong bg-wash/50 px-3 py-8 sm:px-8">
        {frame === 'gate' ? (
          <div lang={language} className="mx-auto max-w-[30rem] rounded-xl border border-rule bg-sheet p-5 shadow-[0_18px_50px_-24px_rgb(14_18_34/0.35)] sm:p-6">
            <h2 className="text-[18px] font-semibold">{L.title}</h2>
            <p className="mt-1 text-[14px] text-ink-2">{L.intro}</p>
            <section className="mt-4">
              <h3 className="text-[15px] font-semibold">
                {title || t('doc.untitled')} {optional && <small className="font-normal text-muted">({L.optional})</small>}
              </h3>
              {previous !== null && previous !== version && <p className="mt-0.5 text-[13px] text-amber">{L.updated(previous, version)}</p>}
              <div className="mt-2 max-h-[280px] overflow-y-auto rounded-md border border-rule px-3 py-2">
                {failed ? (
                  failure
                ) : waiting ? (
                  <Skeleton className="my-1 h-40" />
                ) : body ? (
                  <div className="legal" style={{ fontSize: 14 }} dangerouslySetInnerHTML={{ __html: body }} />
                ) : (
                  <p className="text-[14px] text-muted">{t('doc.emptyBody')}</p>
                )}
              </div>
              <label className="mt-2 flex items-center gap-2 text-[14px] opacity-60">
                <input type="checkbox" disabled />
                {L.agree}
              </label>
              <p className="text-[12px] text-muted">{L.scrollHint}</p>
            </section>
            <button type="button" disabled className="mt-4 h-9 w-full rounded-md bg-ink text-[14px] font-medium text-paper opacity-60">
              {L.submit}
            </button>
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
