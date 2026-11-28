import { UserRound } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import type { ContactChange } from '../model/contact'

export interface ContactViewProps {
  change: ContactChange
}

/**
 * A contact write (E28-5): what it does in one plain sentence — the contact
 * as the backend read it before asking, and its account — then the fields
 * it sets.
 */
export function ContactView({ change }: ContactViewProps) {
  const { t } = useTranslation()
  const tr = t as unknown as (key: string, params?: Record<string, string>) => string
  const name = change.name !== '' ? change.name : t('validation.contacts.unnamed')
  return (
    <section
      className="flex flex-col gap-2 rounded-md border bg-background p-3 text-[13px]"
      aria-label={t('validation.contacts.title')}
    >
      <p className="m-0 flex gap-2 font-medium">
        <UserRound aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        {tr(`validation.contacts.${change.action}`, { name, account: change.account })}
      </p>
      {change.fields.length > 0 && (
        <dl className="m-0 grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1">
          <dt className="text-muted-foreground">{t('validation.contacts.fields')}</dt>
          <dd className="m-0">{change.fields.map((f) => tr(`validation.contacts.field.${f}`)).join(', ')}</dd>
        </dl>
      )}
      {change.replacesList && (
        <p className="m-0 text-[12px] text-muted-foreground">{t('validation.contacts.replacesList')}</p>
      )}
      {change.action === 'update' && (
        <p className="m-0 text-[12px] text-muted-foreground">{t('validation.contacts.changed')}</p>
      )}
    </section>
  )
}
