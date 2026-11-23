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

/** The answer to the second factor; kind "" when none is enrolled. */
export interface FactorAnswer {
  kind: '' | 'totp' | 'recovery' | 'platform'
  /** The TOTP or recovery code. */
  code?: string
  /** The localized text the platform prompt shows. */
  reason?: string
}

/** The passphrase and, when a factor is enrolled, its answer: one attempt. */
export interface Credentials {
  passphrase: string
  factor: FactorAnswer
}

/** A TOTP enrollment waiting for its first code. */
export interface TOTPEnrollment {
  secret: string
  /** The otpauth:// URI an authenticator app reads from the QR code. */
  uri: string
}

const view = ({ passphrase, factor }: Credentials): LockCredentialsView => ({ passphrase, factor: { ...factor } })

/** Leaves this Kleia unlocked, once and for all. */
export async function decline(): Promise<void> {
  await LockService.Decline()
}

/** Sets the first passphrase; Kleia is then locked. */
export async function setPassphrase(passphrase: string): Promise<void> {
  await LockService.SetPassphrase(passphrase)
}

export async function unlock(credentials: Credentials): Promise<void> {
  await LockService.Unlock(view(credentials))
}

/** Locks now; the turn in progress stops. */
export async function lockNow(): Promise<void> {
  await LockService.LockNow()
}

export async function changePassphrase(current: Credentials, next: string): Promise<void> {
  await LockService.ChangePassphrase(view(current), next)
}

/** Turns the lock off. */
export async function disable(current: Credentials): Promise<void> {
  await LockService.Disable(view(current))
}

/** Starts a TOTP enrollment; the factor in place stays until it is confirmed. */
export async function beginTOTP(current: Credentials): Promise<TOTPEnrollment> {
  const { secret, uri } = await LockService.BeginTOTP(view(current))
  return { secret, uri }
}

/** Enrolls the pending TOTP secret with a current code; the recovery codes, once. */
export async function confirmTOTP(code: string): Promise<string[]> {
  return (await LockService.ConfirmTOTP(code)) ?? []
}

/** Starts an enrollment of the platform authenticator. */
export async function beginPlatform(current: Credentials): Promise<void> {
  await LockService.BeginPlatform(view(current))
}

/** Prompts with reason and enrolls the platform authenticator; the recovery codes, once. */
export async function confirmPlatform(reason: string): Promise<string[]> {
  return (await LockService.ConfirmPlatform(reason)) ?? []
}

/** Removes the second factor; the passphrase stays. */
export async function clearFactor(current: Credentials): Promise<void> {
  await LockService.ClearFactor(view(current))
}
