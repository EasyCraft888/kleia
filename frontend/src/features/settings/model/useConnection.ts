import { useCallback, useEffect, useRef, useState } from 'react'
import { accountsApi, type Cancellable, type ConnectView, type IdentityView } from '../api/settings'
import { fingerprint, withoutFilled, type ConnectFields } from './connect'

export interface ConnectionOptions {
  module: string
  id: string
  kind: string
  /** The kind's connect step; undefined for a kind without one. */
  fields: ConnectFields | undefined
  /** Every secret field of the kind (JSON pointers). */
  secrets: readonly string[]
  /** The account edited, as saved: its configuration and stored secrets. */
  stored?: { config: unknown; secrets: Readonly<Record<string, boolean | undefined>> } | undefined
}

export interface Connection {
  /** The kind has a connect step. */
  connectable: boolean
  /** Signed in: by a sign-in of this form, or as saved and unchanged. */
  signedIn: boolean
  /** The account was signed in before this form: "Sign in again". */
  signedInBefore: boolean
  connecting: boolean
  error: unknown
  /** The identities of the sign-in, to pick from when there are several. */
  identities: IdentityView[]
  /** The identity picked, -1 for none yet. */
  chosen: number
  connect: (config: unknown) => void
  /** Picks an identity: the configuration to use. */
  choose: (index: number, config: unknown) => Record<string, unknown>
  /**
   * The configuration as the user changed it: a change of what the sign-in
   * was made with (the client ID) discards it and clears what it filled in.
   */
  changed: (config: unknown) => unknown
  /** The form closes unsaved: the sign-in is discarded. */
  close: () => void
}

interface Pending {
  identities: IdentityView[]
  chosen: number
  base: string
}

/**
 * The connect step of an account form (ADR 0021): the sign-in through the
 * backend, kept per form until Save, discarded on a change of the client
 * or on close. The call in progress is cancelled when the form unmounts.
 */
export function useConnection(
  o: ConnectionOptions,
  apply: (config: Record<string, unknown>) => void,
): Connection {
  const { module, id, kind, fields, secrets, stored } = o
  const [pending, setPending] = useState<Pending | undefined>(undefined)
  const [connecting, setConnecting] = useState(false)
  const [error, setError] = useState<unknown>(undefined)
  const [storedValid, setStoredValid] = useState(true)
  const call = useRef<Cancellable<ConnectView> | undefined>(undefined)

  useEffect(
    () => () => {
      call.current?.cancel()
    },
    [],
  )

  const signedInBefore =
    fields !== undefined && stored !== undefined && fields.secrets.every((p) => stored.secrets[p] === true)
  const storedBase = fields !== undefined && stored !== undefined ? fingerprint(stored.config, fields, secrets) : ''

  const connect = useCallback(
    (config: unknown) => {
      if (fields === undefined) {
        return
      }
      setConnecting(true)
      setError(undefined)
      const base = fingerprint(config, fields, secrets)
      const p = accountsApi.connect(module, id, kind, config)
      call.current = p
      p.then((view) => {
        const identities = view.identities ?? []
        const chosen = identities.length === 1 ? 0 : -1
        setPending({ identities, chosen, base })
        const first = identities[0]
        if (chosen === 0 && first !== undefined) {
          apply({ ...withoutFilled(config, fields), ...(first.config ?? {}) })
        }
      })
        .catch((e: unknown) => {
          setError(e)
        })
        .finally(() => {
          call.current = undefined
          setConnecting(false)
        })
    },
    [apply, fields, id, kind, module, secrets],
  )

  const choose = useCallback(
    (index: number, config: unknown) => {
      const picked = pending?.identities[index]
      if (pending === undefined || picked === undefined || fields === undefined) {
        return withoutFilled(config, fields ?? { filled: [], secrets: [] })
      }
      setPending({ ...pending, chosen: index })
      return { ...withoutFilled(config, fields), ...(picked.config ?? {}) }
    },
    [fields, pending],
  )

  const changed = useCallback(
    (config: unknown) => {
      if (fields === undefined) {
        return config
      }
      const now = fingerprint(config, fields, secrets)
      if (pending !== undefined && now !== pending.base) {
        setPending(undefined)
        void accountsApi.discard(module, id)
        return withoutFilled(config, fields)
      }
      if (pending === undefined && signedInBefore && storedValid && now !== storedBase) {
        setStoredValid(false)
        return withoutFilled(config, fields)
      }
      return config
    },
    [fields, id, module, pending, secrets, signedInBefore, storedBase, storedValid],
  )

  const close = useCallback(() => {
    call.current?.cancel()
    if (pending !== undefined) {
      void accountsApi.discard(module, id)
    }
  }, [id, module, pending])

  const signedIn =
    fields === undefined ? true : pending !== undefined ? pending.chosen >= 0 : signedInBefore && storedValid
  return {
    connectable: fields !== undefined,
    signedIn,
    signedInBefore,
    connecting,
    error,
    identities: pending?.identities ?? [],
    chosen: pending?.chosen ?? -1,
    connect,
    choose,
    changed,
    close,
  }
}
