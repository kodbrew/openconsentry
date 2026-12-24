import { useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Popover as P } from 'radix-ui'
import { Check, ChevronDown, Search } from 'lucide-react'
import { useI18n } from '@/i18n'
import { languageName, matchesLanguage, sortedLanguages } from '@/lib/languages'
import { cn } from '@/lib/utils'

/** A language name with its code beside it, quietly. */
export function LanguageLabel({ code, className }: { code: string; className?: string }) {
  const { locale } = useI18n()
  return (
    <span className={cn('inline-flex min-w-0 items-baseline gap-1.5', className)}>
      <span className="truncate">{languageName(code, locale)}</span>
      <span aria-hidden className="font-mono text-[11px] text-muted uppercase">{code}</span>
    </span>
  )
}

/**
 * A searchable list of languages. Without children it renders a field-like
 * trigger showing the chosen language; with children, they are the trigger.
 */
export function LanguagePicker({
  value,
  onChange,
  exclude = [],
  children,
  id,
  className,
  disabled,
  'aria-label': ariaLabel,
}: {
  value?: string
  onChange: (code: string) => void
  exclude?: string[]
  children?: ReactNode
  id?: string
  className?: string
  disabled?: boolean
  'aria-label'?: string
}) {
  const { t, locale } = useI18n()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const listId = useId()
  const listRef = useRef<HTMLUListElement>(null)
  const items = useMemo(
    () => sortedLanguages(locale).filter((l) => !exclude.includes(l.code) && matchesLanguage(l, query)),
    [locale, exclude, query],
  )

  const choose = (code: string) => {
    onChange(code)
    setOpen(false)
  }
  const move = (to: number) => {
    const next = Math.max(0, Math.min(items.length - 1, to))
    setActive(next)
    listRef.current?.children[next]?.scrollIntoView({ block: 'nearest' })
  }
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') (e.preventDefault(), move(active + 1))
    else if (e.key === 'ArrowUp') (e.preventDefault(), move(active - 1))
    else if (e.key === 'Home') (e.preventDefault(), move(0))
    else if (e.key === 'End') (e.preventDefault(), move(items.length - 1))
    else if (e.key === 'Enter') {
      e.preventDefault()
      if (items[active]) choose(items[active].code)
    }
  }

  return (
    <P.Root
      modal
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (o) {
          setQuery('')
          setActive(Math.max(0, value ? sortedLanguages(locale).filter((l) => !exclude.includes(l.code)).findIndex((l) => l.code === value) : 0))
        }
      }}
    >
      <P.Trigger asChild disabled={disabled}>
        {children ?? (
          <button
            type="button"
            id={id}
            aria-label={ariaLabel}
            className={cn(
              'inline-flex h-9 w-full items-center justify-between gap-2 touch:h-10 rounded-md border border-rule-strong bg-sheet px-3 text-left text-sm text-ink',
              'focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-focus disabled:opacity-60',
              className,
            )}
          >
            {value ? <LanguageLabel code={value} /> : <span className="text-muted">{t('lang.choose')}</span>}
            <ChevronDown className="size-4 shrink-0 text-muted" />
          </button>
        )}
      </P.Trigger>
      <P.Portal>
        <P.Content
          align="start"
          sideOffset={4}
          collisionPadding={8}
          onOpenAutoFocus={(e) => {
            // Focus the search box, not the first item.
            e.preventDefault()
            ;(e.currentTarget as HTMLElement).querySelector('input')?.focus()
          }}
          className="z-50 flex max-h-[min(22rem,var(--radix-popover-content-available-height))] w-[max(15rem,var(--radix-popover-trigger-width))] flex-col overflow-hidden rounded-md border border-rule bg-sheet shadow-lg shadow-ink/10"
        >
          <div className="relative border-b border-rule">
            <Search className="pointer-events-none absolute top-2.5 left-2.5 size-4 text-muted touch:top-3" />
            <input
              role="combobox"
              aria-expanded
              aria-controls={listId}
              aria-activedescendant={items[active] ? `${listId}-${items[active].code}` : undefined}
              aria-label={t('lang.search')}
              placeholder={t('lang.search')}
              className="h-9 w-full bg-transparent pr-3 pl-8 text-[13px] text-ink outline-none placeholder:text-muted touch:h-10 touch:text-base"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
                setActive(0)
              }}
              onKeyDown={onKey}
            />
          </div>
          {items.length === 0 ? (
            <p className="px-3 py-3 text-[13px] text-muted">{t('lang.noMatch')}</p>
          ) : (
            <ul ref={listRef} id={listId} role="listbox" className="min-h-0 flex-1 overflow-y-auto p-1">
              {items.map((l, i) => (
                <li
                  key={l.code}
                  id={`${listId}-${l.code}`}
                  role="option"
                  aria-selected={l.code === value}
                  onMouseMove={() => i !== active && setActive(i)}
                  onClick={() => choose(l.code)}
                  className={cn(
                    'relative flex cursor-default items-baseline justify-between gap-3 rounded py-1.5 pr-2 pl-7 text-[13px] select-none touch:py-2.5',
                    i === active && 'bg-wash',
                  )}
                >
                  {l.code === value && <Check className="absolute top-2 left-2 size-3.5 touch:top-3" />}
                  <span className="truncate">{l[locale]}</span>
                  <span className="font-mono text-[11px] text-muted uppercase">{l.code}</span>
                </li>
              ))}
            </ul>
          )}
        </P.Content>
      </P.Portal>
    </P.Root>
  )
}
