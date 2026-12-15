import { Check, Clock, Minus, RotateCcw, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { Badge } from '@/components/ui/misc'

type DocStatus = 'accepted' | 'missing' | 'outdated' | 'declined' | 'withdrawn' | ''

/** A customer's standing on one document. */
export function DocStatusBadge({ status }: { status: DocStatus }) {
  const { t } = useI18n()
  switch (status) {
    case 'accepted':
      return (
        <Badge tone="seal">
          <Check />
          {t('status.accepted')}
        </Badge>
      )
    case 'outdated':
      return (
        <Badge tone="amber">
          <Clock />
          {t('status.outdated')}
        </Badge>
      )
    case 'declined':
      return (
        <Badge tone="rose">
          <X />
          {t('status.declined')}
        </Badge>
      )
    case 'withdrawn':
      return (
        <Badge tone="rose">
          <RotateCcw />
          {t('status.withdrawn')}
        </Badge>
      )
    default:
      return (
        <Badge>
          <Minus />
          {t('status.missing')}
        </Badge>
      )
  }
}

/** The action recorded by an evidence event. */
export function ActionBadge({ action }: { action: 'accepted' | 'declined' | 'withdrawn' }) {
  return <DocStatusBadge status={action} />
}

/** Version lifecycle state. */
export function VersionBadge({ state }: { state: 'current' | 'draft' | 'scheduled' | 'superseded' }) {
  const { t } = useI18n()
  const tone = state === 'current' ? 'seal' : state === 'draft' ? 'neutral' : state === 'scheduled' ? 'amber' : 'neutral'
  return (
    <Badge tone={tone} className={state === 'superseded' ? 'opacity-70' : undefined}>
      {t(`version.${state}`)}
    </Badge>
  )
}
