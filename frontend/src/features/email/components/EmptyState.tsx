import { Mail } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'

/**
 * No email account is configured: until the settings let the user add one
 * (E10-6), the user guide's configuration page tells how.
 */
export function EmptyState() {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-center gap-2 p-6 text-center">
      <Mail aria-hidden className="size-6 text-muted-foreground" />
      <p className="font-medium">{t('email.noAccount')}</p>
      <p className="text-[12px] text-muted-foreground">{t('email.noAccountHint', { page: t('email.configurationPage') })}</p>
    </div>
  )
}
