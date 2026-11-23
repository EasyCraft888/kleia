import { useCallback, useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { unlock } from '../api/lock'
import { useCredentials } from '../model/useCredentials'
import { backoffWait, useLockAction } from '../model/useLock'
import { CredentialFields, usePlatformName } from './CredentialFields'
import { LockFrame } from './LockFrame'

/** The interval at which the wait is counted down, in milliseconds. */
const TICK_MS = 250

/**
 * The wait the backend imposed after wrong attempts: start it with the
 * milliseconds to wait; it gives the seconds left, 0 once elapsed.
 */
function useBackoff(): { left: number; start: (waitMs: number) => void } {
  const [clock, setClock] = useState<{ until: number; now: number }>({ until: 0, now: 0 })
  const running = clock.now < clock.until
  useEffect(() => {
    if (!running) {
      return
    }
    const timer = setInterval(() => {
      setClock((prev) => ({ ...prev, now: Date.now() }))
    }, TICK_MS)
    return () => {
      clearInterval(timer)
    }
  }, [running])
  const start = useCallback((waitMs: number) => {
    const now = Date.now()
    setClock({ until: now + waitMs, now })
  }, [])
  return { left: Math.max(0, Math.ceil((clock.until - clock.now) / 1000)), start }
}

/**
 * The unlock form, and nothing else, while Kleia is locked: the passphrase
 * and, when one is enrolled, the second factor, sent in one attempt.
 */
export function UnlockScreen() {
  const { t } = useTranslation()
  const { busy, error, submit } = useLockAction()
  const controls = useCredentials('unlock')
  const method = usePlatformName(controls.platform)
  const backoff = useBackoff()
  const waiting = backoff.left > 0
  const prompts = controls.factor === 'platform' && controls.platform !== 'none' && !controls.input.recovery

  return (
    <LockFrame title={t('lock.unlock.title')}>
      <form
        aria-label={t('lock.unlock.form')}
        className="flex flex-col gap-3"
        onSubmit={(event) => {
          event.preventDefault()
          if (waiting || busy) {
            return
          }
          void submit(async () => {
            try {
              await unlock(controls.credentials())
            } catch (failure: unknown) {
              const wait = backoffWait(failure)
              if (wait !== undefined) {
                backoff.start(wait)
              }
              throw failure
            }
          })
        }}
      >
        <CredentialFields controls={controls} label={t('lock.passphrase')} autoFocus />
        {waiting ? (
          <p role="alert" className="text-primary">
            {t('lock.unlock.wait', { count: backoff.left })}
          </p>
        ) : (
          error !== undefined &&
          backoffWait(error) === undefined && (
            <p className="text-primary">
              <ErrorMessage error={error} />
            </p>
          )
        )}
        <Button type="submit" variant="primary" className="self-start" disabled={busy || waiting}>
          {prompts ? t('lock.unlock.withMethod', { method }) : t('lock.unlock.submit')}
        </Button>
      </form>
    </LockFrame>
  )
}
