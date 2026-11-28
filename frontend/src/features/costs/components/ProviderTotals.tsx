import { useId } from 'react'
import { useTranslation } from '@/shared/i18n'
import { ProviderName } from '@/shared/ui/brand-icon'
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card'
import type { CostProvider } from '../api/costs'
import { formatCount } from '../model/month'

function ProviderCard({ provider, money }: { provider: CostProvider; money: (amount: number) => string }) {
  const { t, i18n } = useTranslation()
  const id = useId()
  const unknown = provider.unpriced > 0 && provider.cost === 0
  return (
    <Card aria-labelledby={id} className="gap-1 p-3">
      <CardHeader>
        <CardTitle id={id} className="text-[13px]">
          <ProviderName id={provider.provider} />
        </CardTitle>
      </CardHeader>
      <CardContent className="gap-0.5 font-mono text-[12px]">
        <span className="text-[14px] text-foreground">{unknown ? t('models.costUnknown') : money(provider.cost)}</span>
        <span className="text-muted-foreground">
          {t('costs.tokens', { tokens: formatCount(provider.tokens, i18n.language) })}
        </span>
      </CardContent>
    </Card>
  )
}

/** One card per provider, by decreasing cost. */
export function ProviderTotals({
  providers,
  money,
}: {
  providers: readonly CostProvider[]
  money: (amount: number) => string
}) {
  const { t } = useTranslation()
  return (
    <section className="flex flex-col gap-2">
      <h3 className="text-[12px] font-medium text-muted-foreground">{t('costs.providers')}</h3>
      <div className="grid grid-cols-2 gap-2">
        {providers.map((p) => (
          <ProviderCard key={p.provider} provider={p} money={money} />
        ))}
      </div>
    </section>
  )
}
