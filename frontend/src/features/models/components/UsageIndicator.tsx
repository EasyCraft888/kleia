import { useTranslation } from '@/shared/i18n'
import { formatAmount, formatCompact } from '@/shared/lib/format'
import type { ConversationUsage } from '../api/models'

/** "18.4K tokens · €0.21", monospace, text at 62 %. */
export function UsageIndicator({ usage }: { usage: ConversationUsage }) {
  const { t, i18n } = useTranslation()
  const unknown = usage.unpriced > 0 && usage.cost === 0
  return (
    <div
      aria-label={t('models.usage')}
      role="group"
      className="flex items-center gap-3.5 font-mono text-[12px] whitespace-nowrap text-muted-foreground"
    >
      <span>{t('models.tokens', { tokens: formatCompact(usage.tokens, i18n.language) })}</span>
      <span>{unknown ? t('models.costUnknown') : formatAmount(usage.cost, usage.currency, i18n.language)}</span>
    </div>
  )
}
