import { useI18n } from '@/i18n'
import { languageName } from '@/lib/languages'
import { cn } from '@/lib/utils'
import { Tip } from '@/components/ui/misc'

/**
 * The workspace's languages for one version. With `filled`, each tab shows
 * whether that language has text; `available` greys out languages a
 * published version does not have.
 */
export function LanguageTabs({
  langs,
  value,
  onChange,
  filled,
  available,
  className,
}: {
  langs: string[]
  value: string
  onChange: (l: string) => void
  filled?: (l: string) => boolean
  available?: (l: string) => boolean
  className?: string
}) {
  const { t, locale } = useI18n()
  if (langs.length < 2) return null
  return (
    <div role="tablist" aria-label={t('doc.languages')} className={cn('inline-flex max-w-full gap-0.5 overflow-x-auto rounded-md border border-rule-strong bg-sheet p-0.5', className)}>
      {langs.map((l, i) => {
        const off = available ? !available(l) : false
        const has = filled?.(l)
        const tab = (
          <button
            key={l}
            type="button"
            role="tab"
            aria-selected={value === l}
            disabled={off}
            onClick={() => onChange(l)}
            className={cn(
              'inline-flex h-7 shrink-0 items-center gap-1.5 rounded px-2.5 text-[13px] font-medium whitespace-nowrap transition-colors touch:h-10',
              value === l ? 'bg-ink text-paper' : 'text-ink-2 hover:bg-wash',
              off && 'pointer-events-none opacity-45',
            )}
          >
            {filled && (
              <span
                aria-hidden
                className={cn(
                  'inline-block size-[7px] rounded-full',
                  has ? (value === l ? 'bg-paper' : 'bg-seal') : 'border border-current opacity-60',
                )}
              />
            )}
            {languageName(l, locale)}
            {i === 0 && <span className={cn('text-[11px] font-normal', value === l ? 'text-paper/70' : 'text-muted')}>{t('doc.defaultShort')}</span>}
          </button>
        )
        const tip = off ? t('doc.langNotInVersion') : filled ? (has ? t('doc.langWritten') : t('doc.langEmpty')) : null
        return tip ? (
          <Tip key={l} content={tip} tap={off}>
            {off ? <span className="inline-flex">{tab}</span> : tab}
          </Tip>
        ) : (
          tab
        )
      })}
    </div>
  )
}
