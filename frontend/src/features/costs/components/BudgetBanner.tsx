import { TriangleAlert } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'
import type { CostBudget } from '../api/costs'
import { formatPercent } from '../model/month'

export interface BudgetBannerProps {
  budget: CostBudget
  money: (amount: number) => string
}

/** The budget line of the current month, for warning and exceeded only. */
export function BudgetBanner({ budget, money }: BudgetBannerProps) {
  const { t, i18n } = useTranslation()
  const amounts = { spent: money(budget.spent), limit: money(budget.limit) }
  let text: string
  switch (budget.state) {
    case 'warning':
      text = t('costs.budgetWarning', {
        ...amounts,
        percent: formatPercent(budget.spent / budget.limit, i18n.language),
      })
      break
    case 'exceeded':
      text = t('costs.budgetExceeded', amounts)
      break
    default:
      return null
  }
  return (
    <Alert role="alert">
      <TriangleAlert aria-hidden className="text-primary" />
      <AlertDescription>
        <p>{text}</p>
        {budget.unpriced > 0 && (
          <p className="text-[12px] text-muted-foreground">{t('costs.excludesUnpriced', { n: budget.unpriced })}</p>
        )}
      </AlertDescription>
    </Alert>
  )
}
