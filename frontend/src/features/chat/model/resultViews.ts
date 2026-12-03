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

/**
 * A result view whose result is an answer, not a step (F7-13): the card of
 * a file the assistant made still shows when the steps are hidden.
 */
export interface AnswerView {
  readonly view: ResultView
  readonly answer: true
}

/** Result views keyed by tool name ("files.search"), registered by `app/`. */
export type ResultViews = Readonly<Partial<Record<string, ResultView | AnswerView>>>

/** Marks result views as answers: they show with the steps hidden too. */
export function asAnswers(views: Readonly<Record<string, ResultView>>): Record<string, AnswerView> {
  return Object.fromEntries(Object.entries(views).map(([name, view]) => [name, { view, answer: true as const }]))
}

function viewOf(entry: ResultView | AnswerView): ResultView {
  return typeof entry === 'function' ? entry : entry.view
}

/** The dedicated view of a successful call, or undefined: the text result. */
export function resultView(views: ResultViews | undefined, call: ToolCall): ReactNode {
  const entry = views?.[call.name]
  if (call.status !== 'success' || call.data === undefined || entry === undefined) {
    return undefined
  }
  return viewOf(entry)(call.data, call) ?? undefined
}

/**
 * The view of a successful call whose result is an answer, or undefined:
 * with the steps hidden, a failed or refused call and every step show
 * nothing.
 */
export function answerView(views: ResultViews | undefined, call: ToolCall): ReactNode {
  const entry = views?.[call.name]
  if (entry === undefined || typeof entry === 'function') {
    return undefined
  }
  return resultView(views, call)
}
