import { Children, type ReactNode, type RefObject } from 'react'
import { Dialog as D } from 'radix-ui'
import { X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'

export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  footer,
  wide,
  initialFocus,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  title: ReactNode
  description?: ReactNode
  children?: ReactNode
  footer?: ReactNode
  wide?: boolean
  /** The control to focus when the dialog opens, instead of the first one (the close button). */
  initialFocus?: RefObject<HTMLElement | null>
}) {
  const { t } = useI18n()
  // Children such as `{list.length > 0 && …}` may all be empty: then there is no body.
  const hasBody = Children.toArray(children).length > 0
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-40 bg-ink/30 backdrop-blur-[1px] data-[state=open]:animate-in" />
        <D.Content
          className={cn(
            'fixed top-1/2 left-1/2 z-50 flex max-h-[88dvh] w-[calc(100vw-2rem)] -translate-x-1/2 -translate-y-1/2 flex-col',
            // On a low screen (a phone on its side, more so with its keyboard) the whole dialog scrolls, not only its body.
            'short:max-h-[calc(100dvh-1rem)] short:overflow-y-auto',
            'rounded-lg border border-rule bg-sheet shadow-[0_24px_60px_-20px_rgb(14_18_34/0.35)]',
            wide ? 'max-w-3xl' : 'max-w-lg',
          )}
          onOpenAutoFocus={
            initialFocus
              ? (e) => {
                  e.preventDefault()
                  initialFocus.current?.focus()
                }
              : undefined
          }
        >
          <div className="flex items-start justify-between gap-4 border-b border-rule px-5 py-4">
            <div className="min-w-0">
              <D.Title className="text-[15px] font-semibold">{title}</D.Title>
              {description && <D.Description className="mt-1 text-[13px] text-muted">{description}</D.Description>}
            </div>
            <D.Close className="rounded p-1 text-muted hover:bg-wash hover:text-ink touch:-m-2 touch:p-3" aria-label={t('common.close')}>
              <X className="size-4" />
            </D.Close>
          </div>
          {hasBody && <div className="overflow-y-auto px-5 py-4 short:shrink-0 short:overflow-visible">{children}</div>}
          {footer && <div className={cn('flex flex-wrap justify-end gap-2 px-5 py-3', hasBody && 'border-t border-rule')}>{footer}</div>}
        </D.Content>
      </D.Portal>
    </D.Root>
  )
}
