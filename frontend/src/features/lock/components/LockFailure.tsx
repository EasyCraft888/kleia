import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { useLock } from '../model/useLock'
import { LockFrame } from './LockFrame'

/** The lock could not be read: no shell, the error and a retry (fail closed). */
export function LockFailure() {
  const { t } = useTranslation()
  const { status, retry } = useLock()
  return (
    <LockFrame title={t('lock.failure.title')}>
      {status.kind === 'failed' && (
        <p className="text-primary">
          <ErrorMessage error={status.error} />
        </p>
      )}
      <Button variant="primary" className="self-start" onClick={retry}>
        {t('lock.failure.retry')}
      </Button>
    </LockFrame>
  )
}
