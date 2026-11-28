import { TriangleAlert } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatAmount } from '@/shared/lib/format'
import type { MessageEstimate } from '../api/chat'

/** The smallest cost shown as an amount; below, "< 0.01". */
const COST_FLOOR = 0.01

/** "≈ 1,200 tokens" / "≈ 1 200 tokens", in the locale of the interface. */
export function useTokenCount(): (tokens: number) => string {
  const { t, i18n } = useTranslation()
  return (tokens) =>
    t('chat.estimate.tokens', { count: tokens, tokens: new Intl.NumberFormat(i18n.language).format(tokens) })
}

/**
 * The estimate of the message being written, in the metadata style of the
 * usage of an answer (E7-14): its tokens and, for a priced remote model, its
 * estimated input cost. Its tooltip says it is approximate.
 */
export function EstimateLine({ estimate, className }: { estimate: MessageEstimate; className?: string }) {
  const { t, i18n } = useTranslation()
  const tokens = useTokenCount()(estimate.tokens)
  let line = tokens
  if (estimate.priced && !estimate.local) {
    const cost =
      estimate.cost < COST_FLOOR
        ? t('chat.estimate.costBelow', { amount: formatAmount(COST_FLOOR, estimate.currency, i18n.language) })
        : t('chat.estimate.cost', { amount: formatAmount(estimate.cost, estimate.currency, i18n.language) })
    line = t('chat.estimate.withCost', { tokens, cost })
  }
  return (
    <span
      title={t('chat.estimate.hint')}
      className={cn('font-mono text-[11px] whitespace-nowrap text-muted-foreground', className)}
    >
      {line}
    </span>
  )
}

/**
 * The warning that the message and the conversation may not fit in the
 * model's context window; it does not block sending, and is hidden while an
 * answer streams. Its polite live region stays mounted, empty when there is
 * no warning, so screen readers announce it when it appears (as the chips
 * of E17-4 announce the files being attached).
 */
export function WindowWarning({ shown }: { shown: boolean }) {
  const { t } = useTranslation()
  return (
    <p
      aria-live="polite"
      aria-atomic
      className={cn('items-center gap-1 px-3 pt-2 text-[12px] text-primary', shown ? 'flex' : 'sr-only')}
    >
      {shown && (
        <>
          <TriangleAlert aria-hidden className="size-3 flex-none" />
          {t('chat.estimate.exceedsWindow')}
        </>
      )}
    </p>
  )
}
