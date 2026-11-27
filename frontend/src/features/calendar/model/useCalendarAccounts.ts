import { useCallback, useEffect, useRef, useState } from 'react'
import { listCalendarAccounts, turnCalendarOff, turnCalendarOn, type CalendarAccountView } from '../api/calendar'

export interface CalendarAccountsState {
  /** undefined until the first list arrives. */
  accounts: readonly CalendarAccountView[] | undefined
  /** The account whose calendar is being turned on or off. */
  pending: string | undefined
  /** The last failure, until the next success. */
  error: unknown
  toggle: (mailAccount: string, on: boolean) => void
}

/**
 * The calendars of the connected email accounts; a toggle, failed or not,
 * reloads them. Leaving the section cancels a sign-in under way.
 */
export function useCalendarAccounts(): CalendarAccountsState {
  const [accounts, setAccounts] = useState<readonly CalendarAccountView[] | undefined>(undefined)
  const [pending, setPending] = useState<string | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const signIn = useRef<{ cancel?: () => void } | undefined>(undefined)

  const reload = useCallback(() => {
    listCalendarAccounts()
      .then(setAccounts)
      .catch((err: unknown) => {
        setError(err)
      })
  }, [])

  useEffect(() => {
    reload()
    return () => {
      signIn.current?.cancel?.()
    }
  }, [reload])

  const toggle = useCallback(
    (mailAccount: string, on: boolean) => {
      setPending(mailAccount)
      setError(undefined)
      let call: Promise<void>
      if (on) {
        const started = turnCalendarOn(mailAccount)
        signIn.current = started
        call = started
      } else {
        call = turnCalendarOff(mailAccount)
      }
      call
        .catch((err: unknown) => {
          setError(err)
        })
        .finally(() => {
          signIn.current = undefined
          setPending(undefined)
          reload()
        })
    },
    [reload],
  )

  return { accounts, pending, error, toggle }
}
