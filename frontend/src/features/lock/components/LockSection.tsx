import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { changePassphrase, disable, setPassphrase } from '../api/lock'
import { useLockAction, useLockState } from '../model/useLock'
import { NewPassphraseForm } from './NewPassphraseForm'
import { PassphraseField } from './PassphraseField'

/** Turns the lock off: the current passphrase is checked first. */
function TurnOffForm() {
  const { t } = useTranslation()
  const { busy, error, submit } = useLockAction()
  const [current, setCurrent] = useState('')
  const name = t('lock.section.turnOff')
  return (
    <form
      aria-label={name}
      className="flex max-w-md flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault()
        void submit(() => disable(current))
      }}
    >
      <h3 className="text-[15px] font-semibold">{name}</h3>
      <p className="text-muted-foreground">{t('lock.section.turnOffDescription')}</p>
      <PassphraseField label={t('lock.current')} value={current} onChange={setCurrent} autoComplete="current-password" />
      {error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      <Button type="submit" className="self-start" disabled={busy}>
        {name}
      </Button>
    </form>
  )
}

/**
 * The Lock section of the settings: turn the lock on while Kleia is open;
 * change the passphrase or turn the lock off while it is unlocked.
 */
export function LockSection() {
  const { t } = useTranslation()
  const state = useLockState()
  const [changed, setChanged] = useState(false)
  if (state?.decision === 'open') {
    const name = t('lock.section.turnOn')
    return (
      <div className="flex flex-col gap-4">
        <p className="text-muted-foreground">{t('lock.section.offDescription')}</p>
        <NewPassphraseForm
          name={name}
          newLabel={t('lock.new')}
          confirmLabel={t('lock.confirmNew')}
          onSubmit={setPassphrase}
        >
          <h3 className="text-[15px] font-semibold">{name}</h3>
        </NewPassphraseForm>
      </div>
    )
  }
  if (state?.decision !== 'unlocked') {
    return null
  }
  const change = t('lock.section.change')
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('lock.section.onDescription')}</p>
      <NewPassphraseForm
        name={change}
        newLabel={t('lock.new')}
        confirmLabel={t('lock.confirmNew')}
        withCurrent
        onSubmit={(next, current) => changePassphrase(current, next)}
        onDone={() => {
          setChanged(true)
        }}
      >
        <h3 className="text-[15px] font-semibold">{change}</h3>
        {changed && <p role="status">{t('lock.section.changed')}</p>}
      </NewPassphraseForm>
      <TurnOffForm />
    </div>
  )
}
