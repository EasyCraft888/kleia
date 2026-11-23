import { useCallback, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import type { Credentials, FactorAnswer } from '../api/lock'
import { useLockState } from './useLock'

/** What the owner typed to prove it is them: the passphrase and the factor. */
export interface CredentialsInput {
  passphrase: string
  /** The TOTP code, or the recovery code once `recovery` is chosen. */
  code: string
  /** A recovery code stands in for the factor. */
  recovery: boolean
}

const EMPTY: CredentialsInput = { passphrase: '', code: '', recovery: false }

/** Why the platform prompt appears: shown by the operating system. */
export type PromptPurpose = 'unlock' | 'confirm'

/** The answer to the enrolled factor, from what was typed. */
export function factorAnswer(input: CredentialsInput, factor: string, reason: string): FactorAnswer {
  if (factor !== 'totp' && factor !== 'platform') {
    return { kind: '' }
  }
  const code = input.code.trim()
  if (input.recovery) {
    return { kind: 'recovery', code }
  }
  return factor === 'totp' ? { kind: 'totp', code } : { kind: 'platform', reason }
}

export interface CredentialsControls {
  input: CredentialsInput
  /** none, totp or platform: the factor the fields ask for. */
  factor: string
  /** none, touch_id or windows_hello: the platform authenticator of this machine. */
  platform: string
  update: (patch: Partial<CredentialsInput>) => void
  /** Switches between the factor and a recovery code; the code typed is dropped. */
  toggleRecovery: () => void
  reset: () => void
  /** The credentials of one attempt. */
  credentials: () => Credentials
}

/** The passphrase and the factor answer of a lock form, for the factor enrolled now. */
export function useCredentials(purpose: PromptPurpose): CredentialsControls {
  const { t } = useTranslation()
  const state = useLockState()
  const factor = state?.factor ?? 'none'
  const platform = state?.platform ?? 'none'
  const [input, setInput] = useState<CredentialsInput>(EMPTY)
  const update = useCallback((patch: Partial<CredentialsInput>) => {
    setInput((prev) => ({ ...prev, ...patch }))
  }, [])
  const toggleRecovery = useCallback(() => {
    setInput((prev) => ({ ...prev, code: '', recovery: !prev.recovery }))
  }, [])
  const reset = useCallback(() => {
    setInput(EMPTY)
  }, [])
  const method = t(`lock.factor.method.${platform === 'windows_hello' ? 'windows_hello' : 'touch_id'}`)
  const reason = t(`lock.factor.reason.${purpose}`, { method })
  const credentials = useCallback(
    (): Credentials => ({ passphrase: input.passphrase, factor: factorAnswer(input, factor, reason) }),
    [input, factor, reason],
  )
  return { input, factor, platform, update, toggleRecovery, reset, credentials }
}
