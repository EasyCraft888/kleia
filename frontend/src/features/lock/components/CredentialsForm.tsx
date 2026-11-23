import type { ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import type { Credentials } from '../api/lock'
import { useCredentials } from '../model/useCredentials'
import { useLockAction } from '../model/useLock'
import { CredentialFields } from './CredentialFields'

export interface CredentialsFormProps {
  /** The accessible name of the form, its heading and its submit button. */
  name: string
  description: ReactNode
  /** Runs the action with the current passphrase and second factor. */
  onSubmit: (current: Credentials) => Promise<void>
}

/**
 * An action of the Lock section that proves it is the owner first: the
 * current passphrase and, when one is enrolled, the second factor.
 */
export function CredentialsForm({ name, description, onSubmit }: CredentialsFormProps) {
  const { t } = useTranslation()
  const { busy, error, submit } = useLockAction()
  const current = useCredentials('confirm')
  return (
    <form
      aria-label={name}
      className="flex max-w-md flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault()
        void submit(() => onSubmit(current.credentials())).then((done) => {
          if (done) {
            current.reset()
          }
        })
      }}
    >
      <h3 className="text-[15px] font-semibold">{name}</h3>
      <p className="text-muted-foreground">{description}</p>
      <CredentialFields controls={current} label={t('lock.current')} />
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
