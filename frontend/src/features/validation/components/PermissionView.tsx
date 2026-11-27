import { MessageSquareQuote } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import type { PermissionAskEvent } from '../api/approvals'

const KINDS = ['folders', 'accounts', 'recipients'] as const

export interface PermissionViewProps {
  permission: PermissionAskEvent
}

/**
 * A permission the model asks for (permissions.request, ADR 0079): the
 * tool, the level, the bounds, and the reason, set apart as the model's
 * own words.
 */
export function PermissionView({ permission }: PermissionViewProps) {
  const { t } = useTranslation()
  const constraints = permission.constraints ?? {}
  const kinds = KINDS.filter((kind) => (constraints[kind] ?? []).length > 0)
  const level = permission.level === 'auto' || permission.level === 'confirm' ? permission.level : 'confirm'
  return (
    <section className="flex flex-col gap-3" aria-label={t('validation.permission.section')}>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1.5 text-[13px]">
        <dt className="text-muted-foreground">{t('validation.permission.tool')}</dt>
        <dd className="m-0 min-w-0 break-all">
          <code className="rounded-sm bg-card px-1.5 font-mono text-[12px]">{permission.tool}</code>
        </dd>
        <dt className="text-muted-foreground">{t('validation.permission.level')}</dt>
        <dd className="m-0 font-medium">{t(`validation.permission.levels.${level}`)}</dd>
        <dt className="text-muted-foreground">{t('validation.permission.bounds')}</dt>
        <dd className="m-0 min-w-0">
          {kinds.length === 0 ? (
            t('validation.permission.unbounded')
          ) : (
            <ul className="m-0 flex list-none flex-col gap-1 p-0">
              {kinds.map((kind) => (
                <li key={kind}>
                  <span className="text-muted-foreground">{t(`validation.permission.kinds.${kind}`)}</span>{' '}
                  <span className="font-mono text-[12px] break-all">{(constraints[kind] ?? []).join(', ')}</span>
                </li>
              ))}
            </ul>
          )}
        </dd>
      </dl>
      <figure className="m-0 flex flex-col gap-1 rounded-md border bg-background px-3 py-2">
        <figcaption className="flex items-center gap-1.5 text-[12px] text-muted-foreground">
          <MessageSquareQuote aria-hidden className="size-3.5" />
          {t('validation.permission.reason')}
        </figcaption>
        <blockquote className="m-0 text-[13px] whitespace-pre-wrap italic">{permission.reason}</blockquote>
      </figure>
    </section>
  )
}
