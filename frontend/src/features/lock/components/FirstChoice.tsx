import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { decline, setPassphrase } from '../api/lock'
import { useLockAction } from '../model/useLock'
import { LockFrame } from './LockFrame'
import { NewPassphraseForm } from './NewPassphraseForm'

/**
 * The one-time question: set a passphrase (Kleia then locks), or leave this
 * Kleia unlocked (remembered by the backend).
 */
export function FirstChoice() {
  const { t } = useTranslation()
  const leave = useLockAction()
  return (
    <LockFrame title={t('lock.choice.title')}>
      <p className="text-muted-foreground">{t('lock.choice.description')}</p>
      <NewPassphraseForm
        name={t('lock.choice.set')}
        newLabel={t('lock.passphrase')}
        confirmLabel={t('lock.confirm')}
        onSubmit={setPassphrase}
        autoFocus
      />
      <div className="flex flex-col gap-2 border-t pt-4">
        <p className="text-muted-foreground">{t('lock.choice.leaveDescription')}</p>
        <Button
          className="self-start"
          disabled={leave.busy}
          onClick={() => {
            void leave.submit(decline)
          }}
        >
          {t('lock.choice.leave')}
        </Button>
        {leave.error !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={leave.error} />
          </p>
        )}
      </div>
    </LockFrame>
  )
}
