import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'

export function CopyButton({ value, className, label }: { value: string; className?: string; label?: string }) {
  const { t } = useI18n()
  const [done, setDone] = useState(false)
  return (
    <button
      type="button"
      className={cn('tap inline-flex shrink-0 items-center gap-1 rounded px-1.5 py-1 text-xs text-muted hover:bg-wash hover:text-ink touch:min-w-10 touch:justify-center', className)}
      onClick={async () => {
        await navigator.clipboard.writeText(value)
        setDone(true)
        setTimeout(() => setDone(false), 1500)
      }}
      aria-label={label ?? t('common.copy')}
    >
      {done ? <Check className="size-3.5 text-seal" /> : <Copy className="size-3.5" />}
      {label && <span>{done ? t('common.copied') : label}</span>}
    </button>
  )
}

/** A secret shown once, with a copy button. */
export function SecretBox({ value, note }: { value: string; note: string }) {
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2 rounded-md border border-rule-strong bg-wash px-3 py-2">
        <code className="min-w-0 flex-1 font-mono text-[12.5px] break-all">{value}</code>
        <CopyButton value={value} />
      </div>
      <p className="text-[12.5px] text-amber">{note}</p>
    </div>
  )
}
