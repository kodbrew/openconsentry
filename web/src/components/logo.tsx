import { cn } from '@/lib/utils'

/*
 * The OpenConsentry mark: a closed O and an open C, linked like two links of a chain.
 * The O is the record already kept; the C is the next decision, still open.
 * The over/under weave is drawn with real gaps (no background-coloured halos),
 * so the mark sits on any surface and still reads in a single colour.
 * Source drawings and usage notes: brand/ at the repository root.
 */
const GEOMETRY = {
  // Text sizes and up.
  regular: {
    viewBox: '1.47 5.8 29.06 20.4',
    w: 3.8,
    o: 'M14.38 23.53A8 8 0 1 1 19.04 19.11',
    c: 'M28.33 21.66A8 8 0 0 1 15.3 12.89M19.97 8.47A8 8 0 0 1 28.33 10.34',
    ends: [
      [28.33, 21.66],
      [28.33, 10.34],
    ],
  },
  // Below ~20 px: heavier strokes and wider weave gaps (same drawing as the favicon).
  small: {
    viewBox: '0.86 5.3 30.29 21.4',
    w: 4.4,
    o: 'M13.96 23.84A8.2 8.2 0 1 1 19.4 18.4',
    c: 'M28.64 22.09A8.2 8.2 0 0 1 15.32 13.6M20.75 8.16A8.2 8.2 0 0 1 28.64 9.91',
    ends: [
      [28.64, 22.09],
      [28.64, 9.91],
    ],
  },
} as const

/** The mark alone. The O takes the current text colour; the C takes the seal colour unless `mono`. */
export function Mark({ className, small, mono }: { className?: string; small?: boolean; mono?: boolean }) {
  const g = small ? GEOMETRY.small : GEOMETRY.regular
  return (
    <svg viewBox={g.viewBox} className={cn('h-5 w-auto shrink-0', className)} aria-hidden="true">
      <path d={g.o} fill="none" stroke="currentColor" strokeWidth={g.w} />
      <g className={mono ? undefined : 'text-seal'}>
        <path d={g.c} fill="none" stroke="currentColor" strokeWidth={g.w} />
        {g.ends.map(([cx, cy]) => (
          <circle key={cy} cx={cx} cy={cy} r={g.w / 2} fill="currentColor" />
        ))}
      </g>
    </svg>
  )
}

export function Logo({ compact }: { compact?: boolean }) {
  return (
    <span className={cn('inline-flex items-center gap-[0.42em] text-ink', compact ? 'text-[13px]' : 'text-[15px]')}>
      {/* Mark height is 1.5x the wordmark's cap height, as in brand/svg/logo/openconsentry-logo-color.svg. */}
      <Mark small={compact} className="h-[1.08em]" />
      <span className="tracking-[-0.015em] whitespace-nowrap">
        <span className="font-normal">Open</span>
        <span className="font-semibold">Consentry</span>
      </span>
    </span>
  )
}
