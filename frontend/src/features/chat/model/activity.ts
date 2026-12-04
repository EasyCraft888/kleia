import type { TFunction } from 'i18next'
import type { ToolCall } from './thread'

/**
 * How a tool call reads in the thread (F1-8): the verb of the action and,
 * for a tool Kleia knows, its object. The verb says whether the action is
 * done; a call that did not succeed keeps the verb of the action it was
 * about to do. A tool Kleia does not know (an MCP server, a plugin) reads by
 * its name, with no object. The object comes from the model: plain text,
 * shown as such, never as Markdown or a link.
 */
export function activity(call: ToolCall, t: TFunction): { verb: string; object?: string } {
  const state = call.status === 'success' ? 'done' : 'running'
  // Only the backend tells a tool is known: never guessed from the keys.
  if (call.known !== true) {
    return { verb: t(`tool.activity.unknown.${state}`, { name: call.name }) }
  }
  const verb = (t as unknown as (key: string) => string)(`tool.action.${call.name}.${state}`)
  return call.object === undefined || call.object === '' ? { verb } : { verb, object: call.object }
}

/** The suffix a call that did not succeed reads with. */
const OUTCOMES = {
  refused: 'tool.activity.refused',
  error: 'tool.activity.failed',
  stopped: 'tool.activity.stopped',
} as const

/**
 * The action as one line: "Sent email · Q3 quote", "Sending email · Q3
 * quote — refused". The block's label and the export read it.
 */
export function activityLine(call: ToolCall, t: TFunction): string {
  const { verb, object } = activity(call, t)
  const action = object === undefined ? verb : t('tool.activity.withObject', { verb, object })
  switch (call.status) {
    case 'refused':
    case 'error':
    case 'stopped':
      return t(OUTCOMES[call.status], { action })
    default:
      return action
  }
}
