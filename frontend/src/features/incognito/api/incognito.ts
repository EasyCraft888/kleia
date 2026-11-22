import { Events } from '@wailsio/runtime'
import * as IncognitoService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/incognitoservice'
import { setSilenced } from '@/shared/logging'

const CHANGED_EVENT = 'incognito:changed'

/**
 * Whether a state, as the backend sends it, silences the logger: incognito is
 * on and the Logs switch is in effect. The switches are the ones frozen at
 * activation, so a later change of the settings has no effect until the next
 * activation. Anything malformed keeps the logger on.
 */
export function silencesLogs(state: unknown): boolean {
  if (typeof state !== 'object' || state === null) {
    return false
  }
  const { Active: active, Switches: switches } = state as Record<string, unknown>
  if (active !== true || typeof switches !== 'object' || switches === null) {
    return false
  }
  return (switches as Record<string, unknown>)['Logs'] === true
}

/**
 * Keeps the shared logger in step with incognito: reads the current state,
 * then follows `incognito:changed`. Returns the function that stops it.
 */
export function followIncognitoLogs(): () => void {
  const off = Events.On(CHANGED_EVENT, (event) => {
    setSilenced(silencesLogs(event.data))
  })
  IncognitoService.State()
    .then((state) => {
      setSilenced(silencesLogs(state))
    })
    .catch(() => undefined)
  return off
}
