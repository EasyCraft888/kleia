import type { ReactNode } from 'react'
import type { ToolCall } from './thread'

/**
 * Dedicated view of a tool's structured result (E8-3). It returns null when
 * the data is not what it expects: the tool block then shows the text
 * result. Callbacks (e.g. "open in the side panel") are bound by `app/`.
 * The call itself is passed too, for a view that needs its arguments (the
 * query of a web search).
 */
export type ResultView = (data: unknown, call: ToolCall) => ReactNode

/** Result views keyed by tool name ("files.search"), registered by `app/`. */
export type ResultViews = Readonly<Partial<Record<string, ResultView>>>

/** The dedicated view of a successful call, or undefined: the text result. */
export function resultView(views: ResultViews | undefined, call: ToolCall): ReactNode {
  if (call.status !== 'success' || call.data === undefined) {
    return undefined
  }
  return views?.[call.name]?.(call.data, call) ?? undefined
}
