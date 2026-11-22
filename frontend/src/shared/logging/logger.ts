/**
 * The only place of the interface allowed to write to the console (ESLint
 * `no-console`). While incognito is on with the Logs switch in effect, the
 * logger is silenced (ADR 0030); `setSilenced` is driven by the incognito
 * feature from the `incognito:changed` event.
 */
let silenced = false

export function setSilenced(value: boolean): void {
  silenced = value
}

export function isSilenced(): boolean {
  return silenced
}

/* eslint-disable no-console -- the shared logger is the one allowed console writer */
export const logger = {
  debug(...args: unknown[]): void {
    if (!silenced) {
      console.debug(...args)
    }
  },
  info(...args: unknown[]): void {
    if (!silenced) {
      console.info(...args)
    }
  },
  warn(...args: unknown[]): void {
    if (!silenced) {
      console.warn(...args)
    }
  },
  error(...args: unknown[]): void {
    if (!silenced) {
      console.error(...args)
    }
  },
}
/* eslint-enable no-console */
