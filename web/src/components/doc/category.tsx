import { useI18n } from '@/i18n'
import type { Category } from '@/lib/types'
import { Select } from '@/components/ui/select'
import { Badge } from '@/components/ui/misc'

export const categories: Category[] = ['consent', 'contract', 'notice']

/** The category select of the document form, with one line on what each choice allows. */
export function CategorySelect({
  id,
  value,
  onChange,
  disabled,
}: {
  id?: string
  value: Category
  onChange: (c: Category) => void
  disabled?: boolean
}) {
  const { t } = useI18n()
  return (
    <Select
      id={id}
      value={value}
      onChange={onChange}
      disabled={disabled}
      options={categories.map((c) => ({ value: c, label: t(`category.${c}`), hint: t(`category.${c}Hint`) }))}
    />
  )
}

/** The document's category, or a warning while nobody has confirmed it. */
export function CategoryBadge({ category, confirmed }: { category: Category; confirmed: boolean }) {
  const { t } = useI18n()
  if (!confirmed) return <Badge tone="amber">{t('category.unconfirmed')}</Badge>
  return <Badge>{t(`category.${category}`)}</Badge>
}
