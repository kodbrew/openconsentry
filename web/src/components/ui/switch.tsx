import { Switch as S } from 'radix-ui'
import { cn } from '@/lib/utils'

/** An on/off switch. Give it an aria-label or put it in a label. */
export function Switch({
  checked,
  onCheckedChange,
  disabled,
  className,
  ...props
}: {
  checked: boolean
  onCheckedChange?: (v: boolean) => void
  disabled?: boolean
  className?: string
  id?: string
  'aria-label'?: string
  'aria-describedby'?: string
}) {
  return (
    <S.Root
      checked={checked}
      onCheckedChange={onCheckedChange}
      disabled={disabled}
      className={cn(
        'tap relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border border-transparent transition-colors',
        'bg-rule-strong data-[state=checked]:bg-seal',
        // Disabled: muted like a disabled field, on or off, in both themes (the tokens follow the theme).
        'disabled:cursor-not-allowed disabled:opacity-60 disabled:data-[state=checked]:bg-muted',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink',
        className,
      )}
      {...props}
    >
      <S.Thumb className="pointer-events-none block size-4 translate-x-0.5 rounded-full bg-white shadow-sm transition-transform data-[state=checked]:translate-x-[18px]" />
    </S.Root>
  )
}
