import { SlidersHorizontal } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { countOf, kindsOf, type Constraints } from './constraints'

export interface ConstraintsToggleProps {
  pattern: string
  /** The kinds the rule's tools declare: only their entries are counted. */
  kinds: readonly string[] | null | undefined
  value: Constraints | null | undefined
  open: boolean
  onToggle: () => void
}

/** Shows or hides the constraints of a rule, with how many it holds. */
export function ConstraintsToggle({ pattern, kinds, value, open, onToggle }: ConstraintsToggleProps) {
  const { t } = useTranslation()
  const count = countOf(value, kindsOf(kinds))
  const label = count === 0 ? t('constraints.button') : t('constraints.count', { count })
  return (
    <Button
      variant="ghost"
      size="sm"
      aria-expanded={open}
      aria-label={t('constraints.toggle', { label, pattern })}
      onClick={onToggle}
    >
      <SlidersHorizontal aria-hidden className="size-3.5" />
      {label}
    </Button>
  )
}
