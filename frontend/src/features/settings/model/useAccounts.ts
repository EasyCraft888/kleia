import { useCallback, useState } from 'react'
import { accountsApi, type AccountCheckView, type AccountView } from '../api/settings'

/** The longest account name (ADR 0019). */
export const MAX_ACCOUNT_ID = 32

/** Why a typed account name is refused, as a locale key and its params. */
export interface NameProblem {
  key: 'errors.settings.account_id_invalid' | 'errors.settings.account_id_too_long' | 'errors.settings.account_exists'
  params: Record<string, string>
}

/**
 * An account name as typed, turned into one the backend accepts: accents
 * dropped, lowercase, spaces, "-" and "." as "_", anything else removed,
 * no "_" twice nor first ("Greg Gmail" → "greg_gmail"). The length is
 * left to nameProblem.
 */
export function normalizeAccountName(raw: string): string {
  return raw
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()
    .replace(/[\s.-]+/g, '_')
    .replace(/[^a-z0-9_]/g, '')
    .replace(/_+/g, '_')
    .replace(/^_/, '')
}

/**
 * Checks an account name as it is typed, with the backend's rules:
 * lowercase letters, digits and "_", at most 32 characters, not taken.
 */
export function nameProblem(name: string, taken: readonly string[]): NameProblem | undefined {
  if (name === '') {
    return undefined
  }
  if (!/^[a-z0-9_]+$/.test(name)) {
    return { key: 'errors.settings.account_id_invalid', params: { id: name } }
  }
  if (name.length > MAX_ACCOUNT_ID) {
    return { key: 'errors.settings.account_id_too_long', params: { id: name, max: String(MAX_ACCOUNT_ID) } }
  }
  if (taken.includes(name)) {
    return { key: 'errors.settings.account_exists', params: { id: name } }
  }
  return undefined
}

/** What the accounts section is doing: adding, editing, or neither. */
export type AccountEditor = { mode: 'add' } | { mode: 'edit'; account: AccountView }

export interface AccountsState {
  editor: AccountEditor | undefined
  setEditor: (editor: AccountEditor | undefined) => void
  /** The account whose removal awaits the user's confirmation. */
  removing: string | undefined
  setRemoving: (id: string | undefined) => void
  /** Error of the last removal, from its backend code. */
  failure: unknown
  /** Saves the form; resolves to the error, if any. */
  save: (id: string, kind: string, config: unknown) => Promise<unknown>
  remove: () => Promise<void>
  test: (id: string, kind: string, config: unknown) => Promise<AccountCheckView[]>
}

/** The account operations of a module's settings page; `initial` is the editor open first. */
export function useAccounts(module: string, onChanged: () => void, initial?: AccountEditor): AccountsState {
  const [editor, setEditor] = useState<AccountEditor | undefined>(initial)
  const [removing, setRemoving] = useState<string | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)

  const save = useCallback(
    async (id: string, kind: string, config: unknown) => {
      try {
        if (editor?.mode === 'edit') {
          await accountsApi.update(module, id, config)
        } else {
          await accountsApi.add(module, id, kind, config)
        }
      } catch (error: unknown) {
        return error
      }
      setEditor(undefined)
      onChanged()
      return undefined
    },
    [editor, module, onChanged],
  )

  const remove = useCallback(async () => {
    if (removing === undefined) {
      return
    }
    setFailure(undefined)
    try {
      await accountsApi.remove(module, removing)
      onChanged()
    } catch (error: unknown) {
      setFailure(error)
    }
    setRemoving(undefined)
  }, [module, onChanged, removing])

  const test = useCallback(
    (id: string, kind: string, config: unknown) => accountsApi.test(module, id, kind, config),
    [module],
  )

  return { editor, setEditor, removing, setRemoving, failure, save, remove, test }
}
