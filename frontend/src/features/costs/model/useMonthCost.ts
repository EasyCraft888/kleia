import { useTranslation } from '@/shared/i18n'
import { formatAmount } from '@/shared/lib/format'
import { formatShortMonth } from './month'
import { useCostSummary } from './useCostSummary'

/** "€12.40 · Nov": the cost of the current month, for the sidebar. */
export function useMonthCost(): string | undefined {
  const { t, i18n } = useTranslation()
  const { summary } = useCostSummary('')
  if (summary === undefined) {
    return undefined
  }
  return t('costs.monthCost', {
    amount: formatAmount(summary.cost, summary.currency, i18n.language),
    month: formatShortMonth(summary.month, i18n.language),
  })
}
