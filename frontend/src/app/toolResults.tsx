import type { ReactNode } from 'react'
import type { ToolCall } from '@/features/chat'
import { parseWebSearchResults, WebSearchResults } from '@/features/websearch'

/** A view of a tool's result; null when the data is not what it expects. */
type ToolResultView = (call: ToolCall) => ReactNode

function queryOf(args: unknown): string {
  if (typeof args === 'object' && args !== null && 'query' in args && typeof args.query === 'string') {
    return args.query
  }
  return ''
}

/** The dedicated result views, keyed by tool name (ADR 0011). */
const VIEWS: Record<string, ToolResultView> = {
  'websearch.search': (call) => {
    const results = parseWebSearchResults(call.data)
    return results === null ? null : <WebSearchResults results={results} query={queryOf(call.args)} />
  },
}

/**
 * The dedicated view of a tool call's result, or null: the tool block then
 * shows the result's text (no view, missing or invalid data).
 */
export function renderToolResult(call: ToolCall): ReactNode {
  return VIEWS[call.name]?.(call) ?? null
}
