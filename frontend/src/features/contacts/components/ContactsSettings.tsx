import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Label } from '@/shared/ui/label'
import { Switch } from '@/shared/ui/switch'
import { useContactsAccounts } from '../model/useContactsAccounts'

/**
 * Settings › Contacts (E28-2): the contacts of each connected Gmail or
 * Outlook account, off by default. Turning them on signs in once more in the
 * browser, asking the contacts only; the email account is never changed.
 */
export function ContactsSettings() {
  const { t } = useTranslation()
  const { accounts, pending, error, toggle } = useContactsAccounts()

  return (
    <section aria-labelledby="contacts-accounts-title" className="flex flex-col gap-2 border-t pt-3">
      <h3 id="contacts-accounts-title" className="font-semibold">
        {t('contacts.settings.title')}
      </h3>
      <p className="text-[12px] text-muted-foreground">{t('contacts.settings.hint')}</p>
      {error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      {accounts?.length === 0 && <p className="text-muted-foreground">{t('contacts.settings.empty')}</p>}
      {accounts !== undefined && accounts.length > 0 && (
        <ul className="flex flex-col divide-y rounded-md border">
          {accounts.map((a) => {
            const id = `contacts-on-${a.mailAccount}`
            return (
              <li key={a.mailAccount} className="flex items-center gap-3 px-3 py-2">
                <div className="min-w-0 flex-1">
                  <Label htmlFor={id} className="font-medium">
                    {t('contacts.settings.account', { address: a.address })}
                  </Label>
                  <p className="text-[12px] text-muted-foreground">
                    {t(a.kind === 'microsoft' ? 'contacts.settings.kind.microsoft' : 'contacts.settings.kind.google')}
                    {pending === a.mailAccount && !a.on ? ` · ${t('contacts.settings.signingIn')}` : ''}
                  </p>
                  {a.error !== undefined && a.error !== null && (
                    <p className="text-[12px] text-primary">
                      <ErrorMessage error={a.error} />
                    </p>
                  )}
                </div>
                <Switch
                  id={id}
                  checked={a.on}
                  disabled={pending !== undefined}
                  onCheckedChange={(on) => {
                    toggle(a.mailAccount, on)
                  }}
                />
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
