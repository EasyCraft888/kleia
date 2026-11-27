import { useCallback, useEffect, useRef, useState } from 'react'

/** A connected email account whose account of another module (calendar, contacts) can be turned on. */
export interface LinkedAccount {
  mailAccount: string
}

/** How a settings section lists and switches the accounts of its module. */
export interface LinkedAccountsApi<T extends LinkedAccount> {
  list: () => Promise<T[]>
  /** Signs in in the browser; cancelling the returned promise cancels the sign-in. */
  turnOn: (mailAccount: string) => Promise<void> & { cancel?: () => void }
  turnOff: (mailAccount: string) => Promise<void>
}

export interface LinkedAccountsState<T> {
  /** undefined until the first list arrives. */
  accounts: readonly T[] | undefined
  /** The account being turned on or off. */
  pending: string | undefined
  /** The last failure, until the next success. */
  error: unknown
  toggle: (mailAccount: string, on: boolean) => void
}

/**
 * The accounts a module turns on for the connected email accounts (Settings ›
 * Calendar, Settings › Contacts); a toggle, failed or not, reloads them.
 * Leaving the section cancels a sign-in under way. api must be stable.
 */
export function useLinkedAccounts<T extends LinkedAccount>(api: LinkedAccountsApi<T>): LinkedAccountsState<T> {
  const [accounts, setAccounts] = useState<readonly T[] | undefined>(undefined)
  const [pending, setPending] = useState<string | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const signIn = useRef<{ cancel?: () => void } | undefined>(undefined)

  const reload = useCallback(() => {
    api
      .list()
      .then(setAccounts)
      .catch((err: unknown) => {
        setError(err)
      })
  }, [api])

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
        const started = api.turnOn(mailAccount)
        signIn.current = started
        call = started
      } else {
        call = api.turnOff(mailAccount)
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
    [api, reload],
  )

  return { accounts, pending, error, toggle }
}
