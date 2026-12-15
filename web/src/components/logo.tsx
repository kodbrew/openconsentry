import { cn } from '@/lib/utils'

/** A folded sheet with a seal: the document and its proof. */
export function Mark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" className={cn('size-7', className)} aria-hidden="true">
      <rect width="32" height="32" rx="7" fill="var(--ink)" />
      <path d="M10 8h9l4 4v12H10z" fill="none" stroke="var(--paper)" strokeWidth="2" strokeLinejoin="round" />
      <path d="M19 8v4h4" fill="none" stroke="var(--paper)" strokeWidth="2" strokeLinejoin="round" />
      <circle cx="20.5" cy="22.5" r="4.6" fill="var(--seal)" stroke="var(--ink)" strokeWidth="1.6" />
      <path d="m18.6 22.5 1.3 1.3 2.5-2.7" fill="none" stroke="#fff" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
}

export function Logo({ compact }: { compact?: boolean }) {
  return (
    <span className="inline-flex items-center gap-2">
      <Mark className={compact ? 'size-5' : undefined} />
      <span className={cn('font-semibold tracking-[-0.01em] text-ink', compact ? 'text-[13px]' : 'text-[15px]')}>
        Open<span className="text-seal">Consentry</span>
      </span>
    </span>
  )
}
