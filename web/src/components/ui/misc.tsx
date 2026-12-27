import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Tooltip as T } from 'radix-ui'
import { cn } from '@/lib/utils'

type Tone = 'neutral' | 'seal' | 'amber' | 'rose' | 'ink'
const tones: Record<Tone, string> = {
  neutral: 'bg-wash text-ink-2 border-rule',
  seal: 'bg-seal-wash text-seal border-seal/25',
  amber: 'bg-amber-wash text-amber border-amber/25',
  rose: 'bg-rose-wash text-rose border-rose/25',
  ink: 'bg-ink text-paper border-ink',
}

export function Badge({ tone = 'neutral', children, className }: { tone?: Tone; children: ReactNode; className?: string }) {
  return (
    <span
      className={cn(
        'inline-flex h-5 max-w-full shrink-0 items-center gap-1 rounded border px-1.5 text-xs font-medium whitespace-nowrap [&_svg]:size-3 [&_svg]:shrink-0',
        'max-sm:h-auto max-sm:min-h-5 max-sm:whitespace-normal',
        tones[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

export function Mono({ children, className }: { children: ReactNode; className?: string }) {
  return <code className={cn('font-mono text-[12.5px] text-ink-2', className)}>{children}</code>
}

/** `tap` also opens it with a finger, which cannot hover. For text the page has nowhere else, on something without an action. */
export function Tip({ content, tap, children }: { content: ReactNode; tap?: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <T.Root delayDuration={250} open={open} onOpenChange={setOpen}>
      <T.Trigger
        asChild
        // Without preventDefault the tooltip closes on every click.
        onClick={
          tap
            ? (e) => {
                e.preventDefault()
                setOpen(true)
              }
            : undefined
        }
      >
        {children}
      </T.Trigger>
      <T.Portal>
        <T.Content sideOffset={6} collisionPadding={8} className="z-50 max-w-xs rounded bg-ink px-2 py-1 text-xs text-paper shadow">
          {content}
        </T.Content>
      </T.Portal>
    </T.Root>
  )
}

/** A loading placeholder block. It stays invisible for the first 150 ms (see .skeleton). */
export function Skeleton({ className }: { className?: string }) {
  return <div className={cn('skeleton rounded', className)} />
}

/**
 * A placeholder for one line of text. It sits in the text flow, so a table
 * cell or paragraph keeps the height it will have once the text arrives.
 */
export function Bar({ className }: { className?: string }) {
  return <span aria-hidden className={cn('skeleton inline-block h-[0.85em] w-20 max-w-full rounded-sm align-[-0.08em]', className)} />
}

/** A placeholder shaped and aligned exactly like a Badge, so rows of badges keep their height. */
export function BadgeBar({ className }: { className?: string }) {
  return (
    <span aria-hidden className={cn('skeleton inline-flex h-5 w-16 max-w-full items-center rounded border border-transparent text-xs', className)}>
      {'\u00a0'}
    </span>
  )
}

export function Panel({ children, className }: { children: ReactNode; className?: string }) {
  return <section className={cn('rounded-lg border border-rule bg-sheet', className)}>{children}</section>
}

export function PanelHeader({ title, description, actions }: { title: ReactNode; description?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3 border-b border-rule px-4 py-3">
      <div className="min-w-0">
        <h2 className="text-[14px] font-semibold">{title}</h2>
        {description && <p className="mt-0.5 text-[13px] text-muted">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  )
}

/**
 * What a list will show once it has something, and the one step that fills it.
 * Compact on purpose: about the height of a few rows, not a hero.
 */
export function Empty({
  icon,
  title,
  children,
  action,
  className,
}: {
  icon?: ReactNode
  title: ReactNode
  children?: ReactNode
  action?: ReactNode
  className?: string
}) {
  return (
    <div className={cn('flex flex-col items-center px-6 py-7 text-center', className)}>
      {icon && <div className="mb-2.5 grid size-9 place-items-center rounded-full bg-wash text-muted [&_svg]:size-[18px]">{icon}</div>}
      <p className="text-[14px] font-medium">{title}</p>
      {children && <p className="mt-1 max-w-sm text-[13px] text-muted">{children}</p>}
      {action && <div className="mt-3.5 flex flex-wrap justify-center gap-2">{action}</div>}
    </div>
  )
}

/** `reveal` is for a refused submit: it scrolls to the note, because the button can be a screen below it. */
export function ErrorNote({ error, reveal }: { error: unknown; reveal?: boolean }) {
  const ref = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    if (reveal) ref.current?.scrollIntoView({ block: 'nearest' })
  }, [error, reveal])
  if (!error) return null
  const msg = error instanceof Error ? error.message : String(error)
  return <p ref={ref} role="alert" className="scroll-my-24 rounded-md border border-rose/30 bg-rose-wash px-3 py-2 text-[13px] text-rose">{msg}</p>
}

export function Segmented<T extends string>({
  value,
  onChange,
  options,
  className,
}: {
  value: T
  onChange: (v: T) => void
  options: { value: T; label: ReactNode }[]
  className?: string
}) {
  return (
    <div role="radiogroup" className={cn('inline-flex max-w-full flex-wrap rounded-md border border-rule-strong bg-sheet p-0.5', className)}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button" // the default would submit the form it is in, before the choice counts
          role="radio"
          aria-checked={value === o.value}
          onClick={() => onChange(o.value)}
          className={cn(
            'h-7 rounded px-2.5 text-[13px] font-medium text-muted transition-colors touch:h-10',
            value === o.value && 'bg-ink text-paper',
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}
