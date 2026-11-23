import { useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { useLockAction } from '../model/useLock'
import { PassphraseField } from './PassphraseField'

export interface NewPassphraseFormProps {
  /** The accessible name of the form and the label of its submit button. */
  name: string
  newLabel: string
  confirmLabel: string
  /** The current passphrase, when the action checks it. */
  withCurrent?: boolean
  /** Sends the new passphrase (and the current one, if asked). */
  onSubmit: (next: string, current: string) => Promise<void>
  /** Called once the action succeeded. */
  onDone?: () => void
  autoFocus?: boolean
  children?: ReactNode
}

/**
 * A new passphrase typed twice: the two entries must agree before anything
 * is sent. The backend keeps the minimum length.
 */
export function NewPassphraseForm({
  name,
  newLabel,
  confirmLabel,
  withCurrent = false,
  onSubmit,
  onDone,
  autoFocus = false,
  children,
}: NewPassphraseFormProps) {
  const { t } = useTranslation()
  const { busy, error, submit } = useLockAction()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [mismatch, setMismatch] = useState(false)
  return (
    <form
      aria-label={name}
      className="flex max-w-md flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault()
        if (next !== confirmation) {
          setMismatch(true)
          return
        }
        setMismatch(false)
        void submit(() => onSubmit(next, current)).then((done) => {
          if (done) {
            setCurrent('')
            setNext('')
            setConfirmation('')
            onDone?.()
          }
        })
      }}
    >
      {children}
      {withCurrent && (
        <PassphraseField label={t('lock.current')} value={current} onChange={setCurrent} autoComplete="current-password" />
      )}
      <PassphraseField
        label={newLabel}
        value={next}
        onChange={setNext}
        autoComplete="new-password"
        autoFocus={autoFocus}
      />
      <PassphraseField label={confirmLabel} value={confirmation} onChange={setConfirmation} autoComplete="new-password" />
      {mismatch && (
        <p role="alert" className="text-primary">
          {t('lock.mismatch')}
        </p>
      )}
      {error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      <Button type="submit" variant="primary" className="self-start" disabled={busy}>
        {name}
      </Button>
    </form>
  )
}
