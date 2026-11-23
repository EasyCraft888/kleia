import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { changeLanguage, resolveLanguage, systemLanguages } from '@/shared/i18n'
import { toAppError } from '@/shared/errors'
import { logger } from '@/shared/logging'
import { readLock, readLockLanguage, type LockState } from '../api/lock'

/** Where the reading of the lock stands. */
export type LockStatus =
  | { kind: 'pending' }
  | { kind: 'ready'; state: LockState }
  | { kind: 'failed'; error: unknown }

export interface LockControls {
  status: LockStatus
  /**
   * Runs an action of the lock, then rereads its state (every transition
   * comes from this window: there is no lock event). The action's error is
   * rethrown once the state is reread.
   */
  run: (action: () => Promise<void>) => Promise<void>
  /** Reads the lock again, after a failed reading. */
  retry: () => void
}

const LockContext = createContext<LockControls | undefined>(undefined)

/** Reads the lock; a failure is kept, never thrown (the gate fails closed). */
async function readStatus(): Promise<LockStatus> {
  try {
    return { kind: 'ready', state: await readLock() }
  } catch (error: unknown) {
    logger.error('lock: state unavailable', error)
    return { kind: 'failed', error }
  }
}

/** Reads the lock and shares it with the gate and the lock controls. */
export function LockProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<LockStatus>({ kind: 'pending' })
  const refresh = useCallback(async () => {
    setStatus(await readStatus())
  }, [])
  useEffect(() => {
    let active = true
    void readStatus().then((next) => {
      if (active) {
        setStatus(next)
      }
    })
    return () => {
      active = false
    }
  }, [])
  const run = useCallback(
    async (action: () => Promise<void>) => {
      try {
        await action()
      } finally {
        await refresh()
      }
    },
    [refresh],
  )
  const retry = useCallback(() => {
    setStatus({ kind: 'pending' })
    void refresh()
  }, [refresh])
  const value = useMemo(() => ({ status, run, retry }), [status, run, retry])
  return <LockContext value={value}>{children}</LockContext>
}

/** The lock, inside a LockProvider. */
export function useLock(): LockControls {
  const controls = useContext(LockContext)
  if (controls === undefined) {
    throw new Error('useLock outside a LockProvider')
  }
  return controls
}

/**
 * The lock state, once read; undefined while pending, failed, or outside a
 * LockProvider (the shell rendered without its gate shows no lock control).
 */
export function useLockState(): LockState | undefined {
  const status = useContext(LockContext)?.status
  return status?.kind === 'ready' ? status.state : undefined
}

/**
 * Applies the language override, read through the lock service: the unlock
 * screen follows it while every other service refuses to answer.
 */
export function useLockLanguage(): void {
  useEffect(() => {
    let active = true
    readLockLanguage()
      .then((preference) => {
        if (active) {
          void changeLanguage(resolveLanguage(preference, systemLanguages()))
        }
      })
      .catch((error: unknown) => {
        logger.warn('lock: language preference unavailable', error)
      })
    return () => {
      active = false
    }
  }, [])
}

/** The wait, in milliseconds, a refused attempt imposes; undefined otherwise. */
export function backoffWait(error: unknown): number | undefined {
  const { code, params } = toAppError(error)
  if (code !== 'lock.backoff') {
    return undefined
  }
  const wait = Number(params['wait_ms'])
  return Number.isFinite(wait) && wait > 0 ? wait : undefined
}

export interface LockAction {
  busy: boolean
  /** The error of the last action, until the next one. */
  error: unknown
  /** Runs an action through the lock; resolves whether it succeeded. */
  submit: (action: () => Promise<void>) => Promise<boolean>
}

/** An action of a lock form: busy while it runs, its error kept for display. */
export function useLockAction(): LockAction {
  const { run } = useLock()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(undefined)
  const submit = useCallback(
    async (action: () => Promise<void>) => {
      setBusy(true)
      setError(undefined)
      try {
        await run(action)
        return true
      } catch (failure: unknown) {
        setError(failure)
        return false
      } finally {
        setBusy(false)
      }
    },
    [run],
  )
  return { busy, error, submit }
}
