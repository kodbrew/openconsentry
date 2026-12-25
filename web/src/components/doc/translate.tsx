import { useRef, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ChevronDown, Languages, Loader2, X } from 'lucide-react'
import { ApiError, post } from '@/lib/api'
import { useWsApi } from '@/lib/ws'
import { can, useMe, useWorkspace } from '@/lib/session'
import { languageName } from '@/lib/languages'
import type { TranslationProvider } from '@/lib/types'
import { useI18n } from '@/i18n'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Menu, MenuContent, MenuItem, MenuLabel, MenuTrigger } from '@/components/ui/menu'
import { hasContent, type DraftModel } from './use-draft'

/** The name people know the service by. */
export function providerLabel(p: TranslationProvider) {
  return p === 'deepl' ? 'DeepL' : 'ChatGPT'
}

/** The company the text is sent to. */
function providerCompany(p: TranslationProvider) {
  return p === 'deepl' ? 'DeepL' : 'OpenAI'
}

/**
 * Whether this person may use machine translation here: the workspace allows
 * it, the server has a provider, and they can edit.
 */
export function useMachineTranslation() {
  const me = useMe().data
  const { ws, role } = useWorkspace()
  const providers = me?.translation_providers ?? []
  return { providers, enabled: !!ws.ai_translation && providers.length > 0 && can(role, 'editor') }
}

// The privacy note is shown once per provider per browser session.
const ackKey = (p: TranslationProvider) => `oc.translate.ack.${p}`
const acked = new Set<TranslationProvider>()
function hasAcked(p: TranslationProvider) {
  if (acked.has(p)) return true
  try {
    return sessionStorage.getItem(ackKey(p)) === '1'
  } catch {
    return false
  }
}
function setAcked(p: TranslationProvider) {
  acked.add(p)
  try {
    sessionStorage.setItem(ackKey(p), '1')
  } catch {
    /* storage unavailable: remembered for this page only */
  }
}

interface Pending {
  lang: string
  provider: TranslationProvider
  replacing: boolean
  privacy: boolean
}

export interface TranslateFlow {
  /** The translation in progress, if any. One at a time. */
  running: { lang: string; provider: TranslationProvider } | null
  /** Languages whose text came from machine translation in this visit. */
  machine: Record<string, boolean>
  dismiss: (lang: string) => void
  /** Translate the default language's text into lang, asking first when needed. */
  request: (lang: string, provider: TranslationProvider) => void
  /** The confirmation dialog; render it once. */
  dialog: ReactNode
}

/** Machine translation of the draft's default language into another language. */
export function useTranslateFlow({ docId, def, model }: { docId: string; def: string; model: DraftModel }): TranslateFlow {
  const { t, locale } = useI18n()
  const api = useWsApi()
  const qc = useQueryClient()
  const [pending, setPending] = useState<Pending | null>(null)
  const [running, setRunning] = useState<TranslateFlow['running']>(null)
  const [machine, setMachine] = useState<Record<string, boolean>>({})
  const modelRef = useRef(model)
  modelRef.current = model
  const name = (l: string) => languageName(l, locale)

  const failure = (e: unknown, provider: TranslationProvider) => {
    if (!(e instanceof ApiError)) return (e as Error).message
    const label = providerLabel(provider)
    switch (e.code) {
      case 'translation_failed':
        if (e.details?.reason === 'quota') return t('translate.errQuota', { provider: label })
        if (e.details?.reason === 'auth') return t('translate.errAuth', { provider: label })
        if (e.details?.reason === 'timeout') return t('translate.errTimeout', { provider: label })
        return t('translate.errFailed', { provider: label })
      case 'rate_limited':
        return t('translate.errBusy')
      case 'translation_too_large':
        return t('translate.errTooLarge')
      case 'translation_language_unsupported':
        return t('translate.errLanguage', { provider: label })
      case 'translation_disabled':
      case 'translation_not_configured':
        void qc.invalidateQueries({ queryKey: ['me'] })
        return t('translate.errOff')
      default:
        return e.message
    }
  }

  const run = async (lang: string, provider: TranslationProvider) => {
    const src = modelRef.current.contents[def]
    if (!hasContent(src)) return
    setRunning({ lang, provider })
    try {
      const r = await post<{ title: string; html: string }>(api.path(`/documents/${docId}/translate`), {
        from: def,
        to: lang,
        provider,
        title: src.title,
        html: src.body_html,
      })
      modelRef.current.startLanguage(lang, { language: lang, title: r.title, body_html: r.html })
      setMachine((m) => ({ ...m, [lang]: true }))
    } catch (e) {
      toast.error(failure(e, provider))
    } finally {
      setRunning(null)
    }
  }

  const request = (lang: string, provider: TranslationProvider) => {
    if (running) return
    const p: Pending = { lang, provider, replacing: hasContent(modelRef.current.contents[lang]), privacy: !hasAcked(provider) }
    if (p.replacing || p.privacy) setPending(p)
    else void run(lang, provider)
  }

  const confirm = () => {
    if (!pending) return
    setAcked(pending.provider)
    setPending(null)
    void run(pending.lang, pending.provider)
  }

  const label = pending ? providerLabel(pending.provider) : ''
  const dialog = (
    <Dialog
      open={!!pending}
      onOpenChange={(o) => !o && setPending(null)}
      title={
        pending?.replacing ? t('translate.replaceTitle', { lang: name(pending.lang) }) : t('translate.confirmTitle', { provider: label })
      }
      description={pending?.replacing ? t('translate.replaceHint', { lang: name(pending.lang), def: name(def) }) : undefined}
      footer={
        <>
          <Button onClick={() => setPending(null)}>{t('common.cancel')}</Button>
          <Button variant={pending?.replacing ? 'danger' : 'primary'} onClick={confirm}>
            <Languages />
            {pending?.replacing ? t('translate.replace') : t('translate.start')}
          </Button>
        </>
      }
    >
      {pending && (
        <div className="space-y-2 text-[13.5px]">
          {pending.privacy && (
            <p>
              {t('translate.privacyNote', { company: providerCompany(pending.provider) })} <span className="text-muted">{t('translate.privacyMore')}</span>
            </p>
          )}
          <p className="text-muted">{t('translate.reviewNote')}</p>
        </div>
      )}
    </Dialog>
  )

  return {
    running,
    machine,
    dismiss: (lang) => setMachine((m) => ({ ...m, [lang]: false })),
    request,
    dialog,
  }
}

/** Buttons for an empty language: translate from the default language. */
export function TranslateOptions({
  providers,
  def,
  lang,
  flow,
  primary,
}: {
  providers: TranslationProvider[]
  def: string
  lang: string
  flow: TranslateFlow
  primary?: boolean
}) {
  const { t, locale } = useI18n()
  return (
    <>
      {providers.map((p, i) => (
        <Button key={p} variant={primary && i === 0 ? 'primary' : 'secondary'} disabled={!!flow.running} onClick={() => flow.request(lang, p)}>
          <Languages />
          {t('translate.withProvider', { def: languageName(def, locale), provider: providerLabel(p) })}
        </Button>
      ))}
    </>
  )
}

/** The toolbar action for a language that already has text. */
export function TranslateMenu({ providers, def, lang, flow }: { providers: TranslationProvider[]; def: string; lang: string; flow: TranslateFlow }) {
  const { t, locale } = useI18n()
  const label = t('translate.fromMenu', { def: languageName(def, locale) })
  if (providers.length === 1) {
    return (
      <Button size="sm" variant="ghost" disabled={!!flow.running} onClick={() => flow.request(lang, providers[0])}>
        <Languages />
        {label}
      </Button>
    )
  }
  return (
    <Menu>
      <MenuTrigger asChild>
        <Button size="sm" variant="ghost" disabled={!!flow.running}>
          <Languages />
          {label}
          <ChevronDown className="text-muted" />
        </Button>
      </MenuTrigger>
      <MenuContent>
        <MenuLabel>{t('translate.choose')}</MenuLabel>
        {providers.map((p) => (
          <MenuItem key={p} onSelect={() => flow.request(lang, p)}>
            <Languages />
            {providerLabel(p)}
          </MenuItem>
        ))}
      </MenuContent>
    </Menu>
  )
}

/** Shown in place of the text while it is being translated. */
export function TranslateProgress({ provider, def }: { provider: TranslationProvider; def: string }) {
  const { t, locale } = useI18n()
  return (
    <div role="status" className="flex flex-col items-center rounded-lg border border-rule bg-sheet px-6 py-16 text-center">
      <Loader2 className="size-5 animate-spin text-muted" />
      <p className="mt-3 text-[15px] font-medium">{t('translate.working', { def: languageName(def, locale), provider: providerLabel(provider) })}</p>
      <p className="mt-1 max-w-md text-[13px] text-muted">{t('translate.workingHint')}</p>
    </div>
  )
}

/** A reminder that the text came from a machine. */
export function MachineNotice({ onDismiss }: { onDismiss: () => void }) {
  const { t } = useI18n()
  return (
    <div role="status" className="flex items-start gap-2.5 rounded-lg border border-amber/30 bg-amber-wash px-4 py-2.5 text-[13px] text-amber">
      <Languages className="mt-0.5 size-4 shrink-0" />
      <span className="flex-1">{t('translate.machineNotice')}</span>
      <button type="button" aria-label={t('translate.dismiss')} className="tap rounded p-0.5 hover:bg-amber/10 touch:px-3" onClick={onDismiss}>
        <X className="size-3.5" />
      </button>
    </div>
  )
}
