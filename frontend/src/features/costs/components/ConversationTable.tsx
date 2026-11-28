import { useTranslation } from '@/shared/i18n'
import { providerName } from '@/shared/lib/providers'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table'
import type { CostConversation } from '../api/costs'
import { formatCount } from '../model/month'

function Row({ row, money }: { row: CostConversation; money: (amount: number) => string }) {
  const { t, i18n } = useTranslation()
  const models = row.models ?? []
  const top = models[0]
  const others = models.length - 1
  const incognito = row.incognito
  const unknown = row.unpriced > 0 && row.cost === 0
  return (
    <TableRow>
      <TableCell className="max-w-0">
        <div className={row.deleted || incognito ? 'truncate text-muted-foreground italic' : 'truncate'}>
          {incognito
            ? t('costs.incognito')
            : row.deleted
              ? t('costs.deleted')
              : row.title === ''
                ? t('conversations.untitled')
                : row.title}
        </div>
        {top !== undefined && (
          <div className="flex gap-1.5 font-mono text-[11px] text-muted-foreground">
            <span className="truncate">
              {t('costs.topModel', { model: top.model, provider: providerName(top.provider) })}
            </span>
            {others > 0 && (
              <span title={t('costs.otherModelsLabel', { count: others })}>
                {t('costs.otherModels', { n: others })}
              </span>
            )}
          </div>
        )}
      </TableCell>
      <TableCell className="text-right font-mono text-[12px] text-muted-foreground">
        {formatCount(row.tokens, i18n.language)}
      </TableCell>
      <TableCell className="text-right font-mono text-[12px] whitespace-nowrap">
        {unknown ? t('models.costUnknown') : money(row.cost)}
      </TableCell>
    </TableRow>
  )
}

/** One row per conversation, by decreasing cost. */
export function ConversationTable({
  rows,
  money,
}: {
  rows: readonly CostConversation[]
  money: (amount: number) => string
}) {
  const { t } = useTranslation()
  return (
    <section className="flex flex-col gap-2">
      <h3 className="text-[12px] font-medium text-muted-foreground">{t('costs.conversations')}</h3>
      <Table className="table-fixed">
        <TableHeader>
          <TableRow>
            <TableHead>{t('costs.conversation')}</TableHead>
            <TableHead className="w-20 text-right">{t('costs.tokensColumn')}</TableHead>
            <TableHead className="w-20 text-right">{t('costs.cost')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <Row key={r.incognito ? 'incognito' : r.id} row={r} money={money} />
          ))}
        </TableBody>
      </Table>
    </section>
  )
}
