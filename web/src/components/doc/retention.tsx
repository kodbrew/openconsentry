import { useI18n } from '@/i18n'
import type { MessageKey } from '@/i18n/en'
import type { EvidenceRetention } from '@/lib/types'
import { Input } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'

/** The retention as the form edits it: years as typed. */
export interface RetentionForm {
  keep: boolean
  years: string
  basis: string
}

/** The server's basis of the default retention. */
export const defaultBasis = 'Evidence of the decision'

export function toRetentionForm(r: EvidenceRetention): RetentionForm {
  return r === 'none' ? { keep: false, years: '10', basis: defaultBasis } : { keep: true, years: String(r.years), basis: r.basis }
}

/** The setting to send, or the message key of what is wrong with the form. */
export function fromRetentionForm(f: RetentionForm): { value: EvidenceRetention } | { error: MessageKey } {
  if (!f.keep) return { value: 'none' }
  const years = Number(f.years.trim())
  if (!/^\d+$/.test(f.years.trim()) || years < 1 || years > 100) return { error: 'retention.badYears' }
  const basis = f.basis.trim()
  if (!basis) return { error: 'retention.basisRequired' }
  if ([...basis].length > 200) return { error: 'retention.longBasis' }
  return { value: { years, basis } }
}

export function sameRetention(a: EvidenceRetention, b: EvidenceRetention) {
  if (a === 'none' || b === 'none') return a === b
  return a.years === b.years && a.basis === b.basis
}

/** The evidence retention fields of the document form. Only admins change them. */
export function RetentionFields({
  value,
  onChange,
  disabled,
  error,
}: {
  value: RetentionForm
  onChange: (f: RetentionForm) => void
  disabled?: boolean
  error?: MessageKey
}) {
  const { t } = useI18n()
  return (
    <fieldset className="space-y-3" disabled={disabled}>
      <legend className="block text-[13px] font-medium text-ink">{t('retention.label')}</legend>
      <label className="flex items-center gap-3 text-sm text-ink touch:min-h-10">
        <Switch checked={value.keep} disabled={disabled} onCheckedChange={(keep) => onChange({ ...value, keep })} />
        {t('retention.keep')}
      </label>
      {value.keep && (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-[8rem_1fr]">
          <label className="space-y-1.5 text-[13px] text-ink">
            <span className="block">{t('retention.years')}</span>
            <Input
              type="number"
              inputMode="numeric"
              min={1}
              max={100}
              value={value.years}
              aria-invalid={error === 'retention.badYears' || undefined}
              onChange={(e) => onChange({ ...value, years: e.target.value })}
            />
          </label>
          <label className="space-y-1.5 text-[13px] text-ink">
            <span className="block">{t('retention.basis')}</span>
            <Input
              value={value.basis}
              maxLength={200}
              placeholder={t('retention.basisPlaceholder')}
              required
              aria-invalid={error === 'retention.longBasis' || error === 'retention.basisRequired' || undefined}
              onChange={(e) => onChange({ ...value, basis: e.target.value })}
            />
          </label>
        </div>
      )}
      {error ? (
        <p className="text-[13px] text-rose">{t(error)}</p>
      ) : (
        <p className="text-[13px] text-muted">
          {disabled ? t('retention.adminOnly') : value.keep ? t('retention.hint') : t('retention.noneHint')}
        </p>
      )}
    </fieldset>
  )
}
