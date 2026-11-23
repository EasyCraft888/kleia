import * as LockService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lockservice'
import type { LockCredentialsView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import { isLocale, type LanguagePreference } from '@/shared/i18n'

/** Where the lock stands (ADR 0042). */
export type Decision = 'undecided' | 'open' | 'locked' | 'unlocked'

/** The lock as the interface uses it. */
export interface LockState {
  decision: Decision
  /** none, totp or platform. */
  factor: string
  /** none, touch_id or windows_hello. */
  platform: string
}

const DECISIONS: readonly string[] = ['undecided', 'open', 'locked', 'unlocked']

/** The state the window falls back to when it cannot read the lock. */
export const LOCKED: LockState = { decision: 'locked', factor: 'none', platform: 'none' }

const text = (value: unknown): string => (typeof value === 'string' && value !== '' ? value : 'none')

/**
 * Reads a state as the backend sends it. Anything malformed is "locked": the
 * window never shows the shell on a state it does not understand.
 */
export function parseLock(raw: unknown): LockState {
  if (typeof raw !== 'object' || raw === null) {
    return LOCKED
  }
  const { decision, factor, platform } = raw as Record<string, unknown>
  if (typeof decision !== 'string' || !DECISIONS.includes(decision)) {
    return LOCKED
  }
  return { decision: decision as Decision, factor: text(factor), platform: text(platform) }
}

/** The lock now. */
export async function readLock(): Promise<LockState> {
  return parseLock(await LockService.State())
}

/** The interface language override, readable while locked. */
export async function readLockLanguage(): Promise<LanguagePreference> {
  const value = await LockService.Language()
  return isLocale(value) ? value : ''
}

// The second factor is answered by E21-7; until then, the passphrase alone.
const credentials = (passphrase: string): LockCredentialsView => ({ passphrase, factor: { kind: '' } })

/** Leaves this Kleia unlocked, once and for all. */
export async function decline(): Promise<void> {
  await LockService.Decline()
}

/** Sets the first passphrase; Kleia is then locked. */
export async function setPassphrase(passphrase: string): Promise<void> {
  await LockService.SetPassphrase(passphrase)
}

export async function unlock(passphrase: string): Promise<void> {
  await LockService.Unlock(credentials(passphrase))
}

/** Locks now; the turn in progress stops. */
export async function lockNow(): Promise<void> {
  await LockService.LockNow()
}

export async function changePassphrase(current: string, next: string): Promise<void> {
  await LockService.ChangePassphrase(credentials(current), next)
}

/** Turns the lock off. */
export async function disable(current: string): Promise<void> {
  await LockService.Disable(credentials(current))
}
