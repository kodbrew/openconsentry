import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import type { Appearance } from '@/lib/types'
import { resolveTheme, themeInput, themeVars, type ThemeMode } from '@/lib/theme'
import './gate-preview.css'

// The words of the SDKs' consent gate, in the language of the texts, not of the panel.
// Keep them in step with the SDK labels (the Turkish ones are the approved set).
const labels = {
  en: {
    title: 'Before you continue',
    intro: 'Please read and accept the following.',
    read: 'Read',
    reread: 'Read again',
    readDone: 'Read',
    agree: 'I have read and accept this.',
    optional: 'Optional',
    hint: 'Open and read the text to accept it.',
    submit: 'Continue',
    progress: (n: number, m: number) => `${n} of ${m} required accepted`,
    allDone: (m: number) => `${m} of ${m} required accepted`,
    version: (v: number) => `Version ${v}`,
    accepted: (v: number) => `You accepted v${v}`,
    close: 'Close',
    accept: 'Accept',
    scroll: 'Scroll to the end to accept',
    empty: 'This document has no text yet.',
  },
  tr: {
    title: 'Devam etmeden önce',
    intro: 'Lütfen aşağıdaki metinleri okuyup kabul edin.',
    read: 'Oku',
    reread: 'Tekrar oku',
    readDone: 'Okundu',
    agree: 'Okudum, kabul ediyorum.',
    optional: 'İsteğe bağlı',
    hint: 'Kabul etmek için metni açıp okuyun.',
    submit: 'Devam',
    progress: (n: number, m: number) => `${m} zorunlu metinden ${n} tanesi kabul edildi`,
    allDone: (m: number) => `${m} zorunlu metinden ${m} tanesi kabul edildi`,
    version: (v: number) => `Sürüm ${v}`,
    accepted: (v: number) => `v${v} kabul edilmişti`,
    close: 'Kapat',
    accept: 'Kabul ediyorum',
    scroll: 'Kabul etmek için sonuna kadar kaydırın',
    empty: 'Bu metin henüz eklenmedi.',
  },
}

export type PreviewLang = keyof typeof labels

export interface PreviewDoc {
  title: string
  version: number
  /** The version the customer accepted before, if any. */
  previous?: number | null
  optional?: boolean
  /** Cleaned HTML of the text; a sample text when left out. */
  html?: string | null
}

const sample = {
  en: '<p>These terms explain how you may use the service and what we promise in return.</p><h2>1. Your account</h2><p>You are responsible for the activity on your account. Keep your password private and tell us at once if you think someone else has used it.</p><ul><li>You must be 18 or older to open an account.</li><li>One person may hold one account.</li></ul><h2>2. What we store</h2><table><tr><th>Data</th><th>Kept for</th></tr><tr><td>Account details</td><td>Until you close the account</td></tr><tr><td>Payment records</td><td>10 years</td></tr></table><h2>3. Changes</h2><p>When we change these terms we publish a new version and ask you to accept it before you continue. The version you accepted stays on record with the date and time.</p><h2>4. Contact</h2><p>Questions about these terms go to <a>legal@example.com</a>. We answer within 14 days.</p>',
  tr: '<p>Bu koşullar hizmeti nasıl kullanabileceğinizi ve karşılığında neyi taahhüt ettiğimizi açıklar.</p><h2>1. Hesabınız</h2><p>Hesabınızdaki işlemlerden siz sorumlusunuz. Şifrenizi kimseyle paylaşmayın; başka birinin kullandığını düşünüyorsanız bize hemen bildirin.</p><ul><li>Hesap açmak için 18 yaşından büyük olmalısınız.</li><li>Bir kişi bir hesap açabilir.</li></ul><h2>2. Sakladığımız bilgiler</h2><table><tr><th>Bilgi</th><th>Saklama süresi</th></tr><tr><td>Hesap bilgileri</td><td>Hesap kapanana kadar</td></tr><tr><td>Ödeme kayıtları</td><td>10 yıl</td></tr></table><h2>3. Değişiklikler</h2><p>Koşulları değiştirdiğimizde yeni bir sürüm yayımlar ve devam etmeden önce onaylamanızı isteriz.</p><h2>4. İletişim</h2><p>Sorularınız için <a>hukuk@example.com</a> adresine yazın.</p>',
}

const I = {
  doc: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z" />
      <path d="M14 3v6h6M8 13h8M8 17h5" />
    </svg>
  ),
  chev: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" width="18" height="18">
      <path d="M9 6l6 6-6 6" />
    </svg>
  ),
  check: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M5 12.5l4.5 4.5L19 7.5" />
    </svg>
  ),
  checkThin: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M5 12.5l4.5 4.5L19 7.5" />
    </svg>
  ),
  lock: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <rect x="5" y="11" width="14" height="10" rx="2" />
      <path d="M8 11V8a4 4 0 0 1 8 0v3" />
    </svg>
  ),
  info: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="12" cy="12" r="9" />
      <path d="M12 11v5M12 8h.01" />
    </svg>
  ),
  x: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true">
      <path d="M6 6l12 12M18 6L6 18" />
    </svg>
  ),
  pending: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
      <circle cx="12" cy="12" r="9" strokeDasharray="3 3.3" />
    </svg>
  ),
  done: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="12" cy="12" r="9" />
      <path d="M8 12.5l2.8 2.8L16.5 9.5" />
    </svg>
  ),
}

interface DocState {
  opened: boolean
  reachedEnd: boolean
  agreed: boolean
}

/**
 * The SDKs' consent gate as a customer sees it, in the workspace's appearance, resolved with the same
 * rules as the SDKs. It is a working mock: Read opens the reader, the checkbox unlocks once the text was
 * opened (or read to the end when scrolling is required), and Continue enables when every required
 * document is accepted. Nothing is recorded.
 */
export function GatePreview({
  appearance,
  mode,
  lang,
  docs,
  requireScroll,
  initial = 'none',
  height = 600,
  label,
  startOpen = null,
}: {
  appearance: Appearance | undefined
  mode: ThemeMode
  lang: PreviewLang
  docs: PreviewDoc[]
  requireScroll: boolean
  /** "partial": the first document is already read and accepted. */
  initial?: 'none' | 'partial'
  height?: number
  /** An accessible name for the preview region. */
  label?: string
  /** Open the reader on this document first. */
  startOpen?: number | null
}) {
  const L = labels[lang]
  const th = useMemo(() => resolveTheme(mode, themeInput(appearance, mode)), [appearance, mode])
  const style = { ...themeVars(th), height, colorScheme: mode } as CSSProperties
  const fresh = (): DocState[] =>
    docs.map((_, i) => (initial === 'partial' && i === 0 ? { opened: true, reachedEnd: true, agreed: true } : { opened: false, reachedEnd: false, agreed: false }))
  const [state, setState] = useState<DocState[]>(fresh)
  const [open, setOpen] = useState<number | null>(startOpen)
  const key = docs.map((d) => `${d.title}:${d.version}`).join('|') + initial
  useEffect(() => {
    setState(fresh())
    setOpen(startOpen)
    // Reset only when the documents or the starting state change.
  }, [key])
  const edge = th.derived.accent_needs_edge ? ' edge' : ''
  const up = (s: string) => s.toLocaleUpperCase(lang)
  const unlocked = (s: DocState) => (requireScroll ? s.reachedEnd : s.opened)
  const set = (i: number, patch: Partial<DocState>) => setState((st) => st.map((s, j) => (j === i ? { ...s, ...patch } : s)))
  const required = docs.filter((d) => !d.optional).length
  const accepted = docs.filter((d, i) => !d.optional && state[i]?.agreed).length
  const ready = accepted === required

  let body: ReactNode
  if (open !== null && docs[open]) {
    body = (
      <Reader
        doc={docs[open]}
        lang={lang}
        edge={edge}
        requireScroll={requireScroll}
        onEnd={() => set(open, { reachedEnd: true })}
        onClose={() => setOpen(null)}
        onAccept={() => {
          set(open, { opened: true, reachedEnd: state[open].reachedEnd || !requireScroll, agreed: true })
          setOpen(null)
        }}
        reachedEnd={state[open]?.reachedEnd ?? false}
      />
    )
  } else {
    body = (
      <>
        <div className="ocp-scroll">
          <h2 className="ocp-title">{L.title}</h2>
          <p className="ocp-intro">{L.intro}</p>
          <div className="ocp-docs">
            {docs.map((d, i) => {
              const s = state[i] ?? { opened: false, reachedEnd: false, agreed: false }
              const can = unlocked(s)
              return (
                <section key={i} className="ocp-card" aria-label={d.title}>
                  <div className="ocp-head">
                    <div>
                      <h3 className="ocp-dtitle">{d.title}</h3>
                      <div className="ocp-meta mono">
                        <span>{up(L.version(d.version))}</span>
                        {d.previous != null && d.previous !== d.version && (
                          <>
                            <span aria-hidden="true">·</span>
                            <span>{up(L.accepted(d.previous))}</span>
                          </>
                        )}
                      </div>
                    </div>
                    {d.optional && <span className="ocp-badge mono">{up(L.optional)}</span>}
                  </div>
                  {!can ? (
                    <button type="button" className="ocp-btn ocp-read" onClick={() => (set(i, { opened: true }), setOpen(i))}>
                      {I.doc}
                      <span>{L.read}</span>
                      <span className="chev">{I.chev}</span>
                    </button>
                  ) : (
                    <div className="ocp-row">
                      <button type="button" className="ocp-link" onClick={() => setOpen(i)}>
                        {I.doc}
                        {L.reread}
                      </button>
                      <span className="ocp-readmark">
                        {I.checkThin}
                        {L.readDone}
                      </span>
                    </div>
                  )}
                  <div className="ocp-sep" />
                  <button
                    type="button"
                    role="checkbox"
                    aria-checked={s.agreed}
                    aria-disabled={!can}
                    className="ocp-cbrow"
                    onClick={() => can && set(i, { agreed: !s.agreed })}
                  >
                    <span className={`ocp-cb${!can ? ' locked' : s.agreed ? ' on' + edge : ''}`}>{!can ? I.lock : s.agreed ? I.check : null}</span>
                    <span className={`ocp-cblabel${can ? '' : ' off'}`}>{L.agree}</span>
                  </button>
                  {!can && (
                    <div className="ocp-hint">
                      {I.info}
                      <span>{L.hint}</span>
                    </div>
                  )}
                </section>
              )
            })}
          </div>
        </div>
        <div className="ocp-foot">
          <div className="ocp-progress">
            {ready ? I.done : I.pending}
            <span>{ready ? L.allDone(required) : L.progress(accepted, required)}</span>
          </div>
          {ready ? (
            <button type="button" className={`ocp-btn ocp-primary${edge}`}>
              {L.submit}
            </button>
          ) : (
            <button type="button" className="ocp-btn ocp-disabled" aria-disabled="true">
              {L.submit}
            </button>
          )}
        </div>
      </>
    )
  }
  return (
    <div className="ocp" style={style} lang={lang} role="region" aria-label={label}>
      {body}
    </div>
  )
}

function Reader({
  doc,
  lang,
  edge,
  requireScroll,
  reachedEnd,
  onEnd,
  onClose,
  onAccept,
}: {
  doc: PreviewDoc
  lang: PreviewLang
  edge: string
  requireScroll: boolean
  reachedEnd: boolean
  onEnd: () => void
  onClose: () => void
  onAccept: () => void
}) {
  const L = labels[lang]
  const ref = useRef<HTMLDivElement>(null)
  const [progress, setProgress] = useState(0)
  const html = doc.html === undefined || doc.html === null ? sample[lang] : doc.html
  const measure = () => {
    const el = ref.current
    if (!el) return
    const max = el.scrollHeight - el.clientHeight
    const p = max <= 1 ? 1 : Math.min(1, el.scrollTop / max)
    setProgress(p)
    if (p >= 0.995) onEnd()
  }
  useEffect(measure, [html])
  const atEnd = reachedEnd || progress >= 0.995
  return (
    <div className="ocp-reader">
      <div className="ocp-rhead">
        <div className="tt">
          <h1>{doc.title}</h1>
          <div className="ocp-meta mono">
            <span>{L.version(doc.version).toLocaleUpperCase(lang)}</span>
          </div>
        </div>
        <button type="button" className="ocp-btn ocp-close" onClick={onClose}>
          {I.x}
          <span>{L.close}</span>
        </button>
        <div className="ocp-bar" style={{ width: `${Math.round(progress * 100)}%` }} />
      </div>
      <div className="ocp-rbody" ref={ref} onScroll={measure}>
        {html ? <div className="ocp-doc" dangerouslySetInnerHTML={{ __html: html }} /> : <p className="ocp-empty">{L.empty}</p>}
      </div>
      <div className="ocp-rfoot">
        {requireScroll && !atEnd ? (
          <button type="button" className="ocp-btn ocp-disabled" aria-disabled="true">
            {L.scroll}
          </button>
        ) : (
          <button type="button" className={`ocp-btn ocp-primary${edge}`} onClick={onAccept}>
            {I.check}
            {L.accept}
          </button>
        )}
      </div>
    </div>
  )
}
