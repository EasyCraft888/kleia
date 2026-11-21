import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatAmount } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { formatCount, formatMonth, shiftMonth } from '../model/month'
import { useCostSummary } from '../model/useCostSummary'
import { BudgetBanner } from './BudgetBanner'
import { ConversationTable } from './ConversationTable'
import { DailyHistogram } from './DailyHistogram'
import { ProviderTotals } from './ProviderTotals'

/**
 * The costs of a month, the current one first: total, budget state, daily
 * histogram, providers and conversations.
 */
export function CostsPanel() {
  const { t, i18n } = useTranslation()
  const [month, setMonth] = useState('')
  const { summary, failure } = useCostSummary(month)
  if (summary === undefined) {
    return failure === undefined ? null : (
      <div className="p-4">
        <ErrorMessage error={failure} />
      </div>
    )
  }
  const lng = i18n.language
  const money = (amount: number) => formatAmount(amount, summary.currency, lng)
  const current = summary.month === summary.today.slice(0, 7)
  const conversations = summary.conversations ?? []
  const empty = conversations.length === 0 && summary.tokens === 0
  return (
    <div className="flex flex-col gap-4 p-4">
      <div className="flex items-center justify-between gap-2">
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('costs.previousMonth')}
          onClick={() => {
            setMonth(shiftMonth(summary.month, -1))
          }}
        >
          <ChevronLeft aria-hidden />
        </Button>
        <h2 className="text-[14px] font-semibold capitalize">{formatMonth(summary.month, lng)}</h2>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('costs.nextMonth')}
          disabled={current}
          onClick={() => {
            setMonth(shiftMonth(summary.month, 1))
          }}
        >
          <ChevronRight aria-hidden />
        </Button>
      </div>
      {failure !== undefined && <ErrorMessage error={failure} />}
      {current && summary.budget != null && <BudgetBanner budget={summary.budget} money={money} />}
      <section aria-label={t('costs.total')} className="flex flex-col gap-0.5">
        <p className="font-mono text-[24px] font-semibold tracking-[-0.01em]">{money(summary.cost)}</p>
        <p className="font-mono text-[12px] text-muted-foreground">
          {t('costs.tokens', { tokens: formatCount(summary.tokens, lng) })}
        </p>
        {summary.unpriced > 0 && (
          <p className="text-[12px] text-muted-foreground">{t('costs.excludesUnpriced', { n: summary.unpriced })}</p>
        )}
      </section>
      {empty ? (
        <p className="text-muted-foreground">{t('costs.empty')}</p>
      ) : (
        <>
          <DailyHistogram days={summary.days ?? []} today={summary.today} money={money} />
          <ProviderTotals providers={summary.providers ?? []} money={money} />
          <ConversationTable rows={conversations} money={money} />
        </>
      )}
    </div>
  )
}
