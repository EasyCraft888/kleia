import { Mail } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'

/**
 * No email account is configured: accounts are added in Settings › Modules
 * › Emails (E10-6); the user guide's configuration page gives the details.
 */
export function EmptyState({ onOpenSettings }: { onOpenSettings: (() => void) | undefined }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-center gap-2 p-6 text-center">
      <Mail aria-hidden className="size-6 text-muted-foreground" />
      <p className="font-medium">{t('email.noAccount')}</p>
      <p className="text-[12px] text-muted-foreground">
        {t('email.noAccountHint', { page: t('email.configurationPage') })}
      </p>
      {onOpenSettings !== undefined && (
        <Button variant="link" onClick={onOpenSettings}>
          {t('email.openSettings')}
        </Button>
      )}
    </div>
  )
}
