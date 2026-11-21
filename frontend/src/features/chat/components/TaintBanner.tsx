import { ShieldAlert } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'

/** Full-width banner of a tainted conversation (E7-7). */
export function TaintBanner({ onShowSources }: { onShowSources: () => void }) {
  const { t } = useTranslation()
  return (
    <Alert variant="taint">
      <ShieldAlert aria-hidden />
      <AlertDescription>{t('chat.taint.text')}</AlertDescription>
      <button
        type="button"
        className="cursor-pointer font-semibold underline underline-offset-3"
        onClick={onShowSources}
      >
        {t('chat.taint.sources')}
      </button>
    </Alert>
  )
}
