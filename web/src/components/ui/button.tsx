import { forwardRef, type ButtonHTMLAttributes } from 'react'
import { Slot } from 'radix-ui'
import { Loader2 } from 'lucide-react'
import { cn } from '@/lib/utils'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'dangerOutline' | 'seal'
type Size = 'sm' | 'md' | 'icon'

const variants: Record<Variant, string> = {
  primary: 'bg-ink text-paper hover:bg-ink/90 border border-ink',
  secondary: 'bg-sheet text-ink border border-rule-strong hover:bg-wash',
  ghost: 'text-ink-2 hover:bg-wash hover:text-ink border border-transparent',
  // Dark mode's rose is light, so it takes dark text (white on it is only 2.8:1).
  danger: 'bg-rose text-white dark:text-paper border border-rose hover:bg-rose/90',
  dangerOutline: 'bg-sheet text-rose border border-rose/50 hover:bg-rose/10',
  seal: 'bg-seal text-white border border-seal hover:bg-seal/90',
}
const sizes: Record<Size, string> = {
  sm: 'h-8 px-2.5 text-[13px] gap-1.5 touch:h-auto touch:min-h-10 touch:py-1.5',
  md: 'h-9 px-3.5 text-sm gap-2 touch:h-auto touch:min-h-10 touch:py-1.5',
  icon: 'h-8 w-8 justify-center touch:size-10',
}

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  size?: Size
  loading?: boolean
  asChild?: boolean
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { className, variant = 'secondary', size = 'md', loading, asChild, disabled, children, ...props },
  ref,
) {
  const Comp = asChild ? Slot.Root : 'button'
  return (
    <Comp
      ref={ref}
      className={cn(
        'inline-flex max-w-full shrink-0 items-center rounded-md font-medium whitespace-nowrap transition-colors max-sm:whitespace-normal',
        'disabled:pointer-events-none disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0',
        variants[variant],
        sizes[size],
        className,
      )}
      disabled={disabled || loading}
      {...props}
    >
      {asChild ? (
        children
      ) : (
        <>
          {loading && <Loader2 className="animate-spin" />}
          {children}
        </>
      )}
    </Comp>
  )
})
