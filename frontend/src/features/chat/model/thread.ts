import type { AgentEvent, AttachmentInfo, ChatState } from '../api/chat'

/** Status of a tool call as the interface shows it (E7-4); stopped: a sub-agent stopped before its end (E37-3). */
export type ToolStatus = 'running' | 'awaiting' | 'success' | 'refused' | 'error' | 'stopped'

/** The tools of the sub-agents (E37-3): a delegate block stays running while its sub-agent works. */
export const DELEGATE_TOOL = 'core.delegate'
export const WAIT_TOOL = 'core.subagent_wait'

/** The codes of a sub-agent's stop: the stop is read from the code, never the status. */
const STOP_CODES = ['subagent.stopped', 'subagent.stopped_answer_ended', 'subagent.cancelled_by_user']

export interface ToolCall {
  id: string
  name: string
  args: unknown
  status: ToolStatus
  /** Backend status (command.Status), when finished. */
  outcome?: string
  result?: string
  /** Structured data of a successful result, for its view (ADR 0011). Untrusted: validate before use. */
  data?: unknown
  durationMs?: number
  startedAt?: number
  chain?: string[]
  /** Error code of a failed call (E7-12), or why a sub-agent stopped (E37-3). */
  error?: ThreadError
  /** The validation awaited on this block and the status to restore once answered (E37-3). */
  approval?: { id: string; prior: ToolStatus }
  /** A running sub-agent's step (E37-4): the tool it runs, "" between calls; live only, never saved. */
  step?: string
  /** Kleia knows the tool, as the backend tells (F1-8): the call reads as an action. */
  known?: boolean
  /** The object of the action, one line of plain text from the model's arguments (F1-8). */
  object?: string
}

/** A piece of an assistant turn, in the order it happened: a text, or a tool call by its id (F1-8). */
export type TurnPart = { kind: 'text'; text: string } | { kind: 'tool'; id: string }

/** Usage and cost of one model call, computed at the time of the exchange. */
export interface CallUsage {
  inputTokens: number
  outputTokens: number
  cost: number
  priced: boolean
  local: boolean
  /** Estimated tokens of skills in the call, included in inputTokens (E18-9). */
  skillTokens?: number
  /** The model called, when the backend knows it. */
  provider?: string
  model?: string
  /** The tool call that made this model call: a sub-agent's delegation (E37-2); absent for the assistant's own. */
  callId?: string
}

/** Kind of an attachment (ADR 0030). */
export type AttachmentKind = 'image' | 'text' | 'pdf' | 'office' | 'audio' | 'video'

/** An attachment of a user turn: metadata only; its bytes come from `attachmentUrl(id)` (E17-2). */
export interface Attachment {
  id: string
  name: string
  mediaType: string
  size: number
  kind: AttachmentKind
  /** False when its bytes are no longer stored (E17-7). */
  available: boolean
  /** Page count of a document, when known. */
  pages?: number
  /** Length of an audio or video file, in seconds, when known. */
  durationSeconds?: number
  /** Line count of a text file, when known (E17-9). */
  lines?: number
  /** A text over the text budget: the user chooses before sending. */
  overflow?: TextOverflow
  /** How a text over the budget reaches the model: its head, or its summary. */
  derived?: Derived
  /** A PDF with no selectable text (E17-10): only a model that reads PDFs natively reads it. */
  noText?: boolean
  /** The sheets of a spreadsheet cut to the row limit (E17-11): the model reads their first rows. */
  sheets?: SheetCut[]
}

/** A sheet the model reads `shown` of the `total` rows of, its header row aside. */
export interface SheetCut {
  sheet: string
  shown: number
  total: number
}

/** A text over the text budget: its decoded size and the budget in bytes, its lines and those that fit. */
export interface TextOverflow {
  size: number
  limit: number
  lines: number
  keptLines: number
}

/** What the model reads of a text over the budget (E17-9). */
export type Derived = { mode: 'truncated'; lines: number } | { mode: 'summary'; chunks: number }

export interface Turn {
  role: 'user' | 'assistant'
  /** The whole text of the turn; an answer's texts of several model calls are separated by a blank line. */
  text: string
  at?: Date
  /** The tool calls, by id: their state. */
  toolCalls: ToolCall[]
  /** An answer's texts and tool calls, in the order they happened (F1-8); empty for a user turn. */
  parts: TurnPart[]
  /** Model calls of an assistant turn (E7-14); absent for older messages. */
  usage?: CallUsage[]
  /** Attachments of a user turn, in the order the user attached them; absent when none. */
  attachments?: Attachment[]
  /** The error an assistant turn ended on, as saved (ADR 0089); absent for a turn that did not fail. */
  failure?: ThreadError
  /** Position, in the stored history, of the message that opened the turn (ADR 0090); absent for a live turn. */
  index?: number
  /** A final answer of the model, which a fork can start from (ADR 0091); set by the backend. */
  forkable?: boolean
}

export interface ThreadError {
  code: string
  params: Record<string, string>
}

export interface Thread {
  turns: Turn[]
  /** Title of the opened conversation, as saved; absent before it is opened. */
  title?: string
  running: boolean
  tainted: boolean
  /** Currency of the costs (the budget's). */
  currency?: string
  /** Finished in error, cancellation included. */
  error?: ThreadError
  /** Notices about the conversation (codes, not errors), one per code, until the next message (E17-3). */
  notices: ThreadError[]
}

export const EMPTY: Thread = { turns: [], running: false, tainted: false, notices: [] }

/** Maps a backend status (command.Status) to a display status. */
export function toolStatus(outcome: string | undefined): ToolStatus {
  switch (outcome) {
    case undefined:
    case '':
      return 'running'
    case 'success':
      return 'success'
    case 'rejected':
    case 'forbidden':
      return 'refused'
    default:
      return 'error'
  }
}

/** Thread of an opened conversation. */
export function fromState(state: ChatState): Thread {
  return {
    title: state.title,
    running: state.running,
    tainted: state.tainted,
    currency: state.currency,
    notices: [],
    turns: (state.messages ?? []).map((m) => {
      const role = m.role === 'user' ? 'user' : 'assistant'
      const toolCalls = (m.toolCalls ?? []).map((c) => {
        const call: ToolCall = { id: c.id, name: c.name, args: c.args, status: toolStatus(c.status) }
        if (c.status !== undefined && c.status !== '') {
          call.outcome = c.status
        }
        if (c.result !== undefined && c.result !== '') {
          call.result = c.result
        }
        if (c.data != null) {
          call.data = c.data
        }
        if (c.error != null) {
          call.error = { code: c.error.code, params: {} }
        }
        return activityOf(c.name === DELEGATE_TOOL ? reopenedDelegate(call, state.running) : call, c)
      })
      const turn: Turn = {
        role,
        text: m.text,
        toolCalls,
        parts: role === 'user' ? [] : turnParts(m.parts, m.text, toolCalls),
      }
      if (m.at !== undefined && m.at !== '') {
        turn.at = new Date(m.at)
      }
      if (m.usage != null && m.usage.length > 0) {
        turn.usage = m.usage.map((u) => ({ ...u }))
      }
      if (m.attachments != null && m.attachments.length > 0) {
        turn.attachments = m.attachments.map(toAttachment)
      }
      if (m.failure != null) {
        turn.failure = { code: m.failure.code, params: params(m.failure.params) }
      }
      turn.index = m.index
      if (m.forkable === true) {
        turn.forkable = true
      }
      return turn
    }),
  }
}

/** A call with how it reads, as the backend tells it (F1-8). */
function activityOf(call: ToolCall, told: { known?: boolean; object?: string }): ToolCall {
  const next: ToolCall = told.known === true ? { ...call, known: true } : call
  if (told.object !== undefined && told.object !== '') {
    next.object = told.object
  }
  return next
}

/**
 * The parts of a reopened answer, as saved (F1-8). An answer without them
 * (an older backend) reads as its calls, then its text.
 */
function turnParts(
  saved: readonly ({ kind: string; text?: string; callId?: string } | null)[] | null | undefined,
  text: string,
  toolCalls: readonly ToolCall[],
): TurnPart[] {
  const parts: TurnPart[] = []
  for (const part of saved ?? []) {
    if (part?.kind === 'text' && part.text !== undefined && part.text !== '') {
      parts.push({ kind: 'text', text: part.text })
    } else if (part?.kind === 'tool' && part.callId !== undefined && toolCalls.some((c) => c.id === part.callId)) {
      parts.push({ kind: 'tool', id: part.callId })
    }
  }
  if (parts.length > 0) {
    return parts
  }
  const legacy: TurnPart[] = toolCalls.map((c) => ({ kind: 'tool', id: c.id }))
  return text === '' ? legacy : [...legacy, { kind: 'text', text }]
}

/** The state of a sub-agent, as its delegate call's data says it once the message ended (ADR 0061). */
function subAgentState(data: unknown): { state?: string; code?: string } {
  if (data === null || typeof data !== 'object') {
    return {}
  }
  const { state, code } = data as Record<string, unknown>
  return {
    ...(typeof state === 'string' ? { state } : {}),
    ...(typeof code === 'string' && code !== '' ? { code } : {}),
  }
}

/**
 * A reopened delegate block shows its sub-agent's final state, from the
 * late data of its call: done, failed or stopped with its code; still
 * running only while the message runs.
 */
export function reopenedDelegate(call: ToolCall, running: boolean): ToolCall {
  if (call.status !== 'success') {
    return call
  }
  const { state, code } = subAgentState(call.data)
  const next: ToolCall = { ...call }
  if (code !== undefined) {
    next.error = { code, params: {} }
  }
  switch (state) {
    case 'running':
      next.status = running ? 'running' : 'stopped'
      break
    case 'failed':
      next.status = 'error'
      break
    case 'stopped':
      // As live: a stop is read from its code; a lifetime's end is an error.
      next.status = code !== undefined && STOP_CODES.includes(code) ? 'stopped' : 'error'
      break
    default:
      break
  }
  return next
}

/** A delegate call's sub-agent has started and works: its data says so (not before its call returned). */
export function subAgentWorking(call: ToolCall): boolean {
  return (
    call.name === DELEGATE_TOOL &&
    (call.status === 'running' || call.status === 'awaiting') &&
    subAgentState(call.data).state === 'running'
  )
}

/** The model a delegate call's sub-agent runs on, "provider/model"; none on calls saved before E37-4. */
export function delegateModel(call: ToolCall): string | undefined {
  const data = call.data
  if (data === null || typeof data !== 'object') {
    return undefined
  }
  const { model } = data as Record<string, unknown>
  return typeof model === 'string' && model !== '' ? model : undefined
}

/** The sub-agents a wait block waits for: the named ones, then those its result read; empty: every one. */
export function waitedNames(call: ToolCall): string[] {
  const args = call.args
  if (args !== null && typeof args === 'object' && Array.isArray((args as { names?: unknown }).names)) {
    const names = (args as { names: unknown[] }).names.filter((n): n is string => typeof n === 'string')
    if (names.length > 0) {
      return names
    }
  }
  const data = call.data
  if (data !== null && typeof data === 'object' && Array.isArray((data as { subagents?: unknown }).subagents)) {
    return (data as { subagents: unknown[] }).subagents
      .map((s) => (s !== null && typeof s === 'object' ? (s as { name?: unknown }).name : undefined))
      .filter((n): n is string => typeof n === 'string')
  }
  return []
}

function findCall(thread: Thread, test: (call: ToolCall) => boolean): ToolCall | undefined {
  for (const turn of thread.turns) {
    const call = turn.toolCalls.find(test)
    if (call !== undefined) {
      return call
    }
  }
  return undefined
}

const KINDS: readonly AttachmentKind[] = ['image', 'text', 'pdf', 'office', 'audio', 'video']

function positive(n: unknown): number | undefined {
  return typeof n === 'number' && Number.isFinite(n) && n > 0 ? n : undefined
}

export function toAttachment(a: AttachmentInfo): Attachment {
  // An unknown kind (a newer backend) shows as a plain file.
  const kind = KINDS.find((k) => k === a.kind) ?? 'text'
  // Only an explicit false is a missing blob: a registered attachment is there.
  const available = (a.available as unknown) !== false
  const out: Attachment = { id: a.id, name: a.name, mediaType: a.mediaType, size: a.size, kind, available }
  const pages = positive(a.pages)
  if (pages !== undefined) {
    out.pages = Math.round(pages)
  }
  const duration = positive(a.durationSeconds)
  if (duration !== undefined) {
    out.durationSeconds = duration
  }
  const lines = positive(a.lines)
  if (lines !== undefined) {
    out.lines = Math.round(lines)
  }
  if (a.overflow != null) {
    out.overflow = {
      size: a.overflow.size,
      limit: a.overflow.limit,
      lines: a.overflow.lines,
      keptLines: a.overflow.keptLines,
    }
  }
  const derived = toDerived(a.derived)
  if (derived !== undefined) {
    out.derived = derived
  }
  if (a.noText === true) {
    out.noText = true
  }
  const sheets = (a.sheets ?? []).filter((s) => positive(s.shown) !== undefined && positive(s.total) !== undefined)
  if (sheets.length > 0) {
    out.sheets = sheets.map((s) => ({ sheet: s.sheet, shown: s.shown, total: s.total }))
  }
  return out
}

function toDerived(d: AttachmentInfo['derived']): Derived | undefined {
  if (d == null) {
    return undefined
  }
  if (d.mode === 'truncated') {
    return { mode: 'truncated', lines: d.lines ?? 0 }
  }
  return d.mode === 'summary' ? { mode: 'summary', chunks: d.chunks ?? 0 } : undefined
}

function params(raw: Record<string, string | undefined> | null | undefined): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [key, value] of Object.entries(raw ?? {})) {
    out[key] = value ?? ''
  }
  return out
}

function withoutError(thread: Thread): Omit<Thread, 'error'> {
  const rest: Omit<Thread, 'error'> = {
    turns: thread.turns,
    running: thread.running,
    tainted: thread.tainted,
    notices: thread.notices,
  }
  if (thread.currency !== undefined) {
    rest.currency = thread.currency
  }
  return rest
}

/**
 * The failed last turn resumes (ADR 0089): its error goes, the answer
 * streams again into it.
 */
export function resumed(thread: Thread): Thread {
  const rest: Omit<Thread, 'error'> = { ...withoutError(thread), running: true }
  const last = thread.turns.at(-1)
  if (last?.failure === undefined) {
    return rest
  }
  const turn: Turn = { ...last }
  delete turn.failure
  return { ...rest, turns: [...thread.turns.slice(0, -1), turn] }
}

/** Adds the user's message, with its attachments, and an empty assistant turn, before the answer. */
export function sent(thread: Thread, text: string, at: Date, attachments: Attachment[] = []): Thread {
  // The notices were told: the next message clears them.
  const rest: Omit<Thread, 'error'> = { ...withoutError(thread), running: true, notices: [] }
  const user: Turn = { role: 'user', text, at, toolCalls: [], parts: [] }
  if (attachments.length > 0) {
    user.attachments = attachments
  }
  return {
    ...rest,
    turns: [...thread.turns, user, { role: 'assistant', text: '', toolCalls: [], parts: [] }],
  }
}

/**
 * Sends the user's turn at `position` again with a new text (ADR 0090): the
 * turns after it are removed, its attachments stay, and an empty assistant
 * turn waits for the answer.
 */
export function edited(thread: Thread, position: number, text: string, at: Date): Thread {
  const turn = thread.turns[position]
  if (turn === undefined) {
    return thread
  }
  const rest: Omit<Thread, 'error'> = { ...withoutError(thread), running: true, notices: [] }
  return {
    ...rest,
    turns: [
      ...thread.turns.slice(0, position),
      { ...turn, text, at },
      { role: 'assistant', text: '', toolCalls: [], parts: [] },
    ],
  }
}

/**
 * The error and notices of the live thread kept over a reloaded one (a
 * request saved): the failure saved on the last turn is shown there, not
 * twice. Another error stays: a message refused before it was added, or an
 * edit refused on a conversation whose last turn failed with another error.
 */
export function keepError(thread: Thread, reloaded: Thread): Partial<Pick<Thread, 'error' | 'notices'>> {
  const saved = thread.error !== undefined && sameError(reloaded.turns.at(-1)?.failure, thread.error)
  return {
    ...(thread.error === undefined || saved ? {} : { error: thread.error }),
    ...(thread.notices.length === 0 ? {} : { notices: thread.notices }),
  }
}

function sameError(saved: ThreadError | undefined, live: ThreadError): boolean {
  if (saved?.code !== live.code) {
    return false
  }
  const keys = Object.keys(live.params)
  return keys.length === Object.keys(saved.params).length && keys.every((key) => saved.params[key] === live.params[key])
}

function withLastAssistant(thread: Thread, update: (turn: Turn) => Turn): Thread {
  const turns = [...thread.turns]
  const last = turns.at(-1)
  if (last?.role === 'assistant') {
    turns[turns.length - 1] = update(last)
  } else {
    turns.push(update({ role: 'assistant', text: '', toolCalls: [], parts: [] }))
  }
  return { ...thread, turns }
}

function updateCall(thread: Thread, id: string, update: (call: ToolCall) => ToolCall): Thread {
  return {
    ...thread,
    turns: thread.turns.map((turn) =>
      turn.toolCalls.some((c) => c.id === id)
        ? { ...turn, toolCalls: turn.toolCalls.map((c) => (c.id === id ? update(c) : c)) }
        : turn,
    ),
  }
}

function parseArgs(raw: unknown): unknown {
  if (typeof raw === 'string') {
    try {
      return JSON.parse(raw) as unknown
    } catch {
      return raw
    }
  }
  return raw
}

/**
 * Streamed text joins the answer: it continues the last text part, or
 * starts a new one after a tool call, separated from the earlier text by a
 * blank line as the reopened answer reads.
 */
function withText(turn: Turn, delta: string): Turn {
  if (delta === '') {
    return turn
  }
  const last = turn.parts.at(-1)
  if (last?.kind === 'text') {
    return {
      ...turn,
      text: turn.text + delta,
      parts: [...turn.parts.slice(0, -1), { kind: 'text', text: last.text + delta }],
    }
  }
  return {
    ...turn,
    text: turn.text + (turn.text === '' ? '' : '\n\n') + delta,
    parts: [...turn.parts, { kind: 'text', text: delta }],
  }
}

/** Applies an event of the agent loop to the thread. */
export function apply(thread: Thread, event: AgentEvent, now: number = Date.now()): Thread {
  switch (event.kind) {
    case 'text':
      return withLastAssistant({ ...thread, running: true }, (turn) => withText(turn, event.text ?? ''))
    case 'tool_call_started': {
      const call = event.toolCall
      if (call == null) {
        return thread
      }
      const started: ToolCall = {
        id: call.id,
        name: call.name,
        args: parseArgs(call.args),
        status: 'running',
        startedAt: now,
      }
      return withLastAssistant(thread, (turn) => ({
        ...turn,
        toolCalls: [...turn.toolCalls, activityOf(started, call)],
        parts: [...turn.parts, { kind: 'tool', id: call.id }],
      }))
    }
    case 'approval_requested': {
      const approval = event.approval
      if (approval == null) {
        return thread
      }
      // The pending call is the one the request names: the call itself, or
      // the delegate call of the sub-agent that asks, in any turn.
      const callId = approval.callId ?? ''
      if (callId === '' || findCall(thread, (c) => c.id === callId) === undefined) {
        return thread
      }
      return updateCall(thread, callId, (c) => {
        const next: ToolCall = {
          ...c,
          status: 'awaiting',
          approval: { id: approval.id, prior: c.approval?.prior ?? c.status },
        }
        // The chain names who asks for this very tool; a sub-agent's
        // request leaves its delegate block's name as is.
        if (approval.tool === c.name) {
          next.chain = approval.chain ?? []
        }
        return next
      })
    }
    case 'approval_resolved': {
      const id = event.approval?.id
      const call = findCall(thread, (c) => c.approval !== undefined && c.approval.id === id)
      if (call === undefined) {
        return thread
      }
      return updateCall(thread, call.id, (c) => {
        const { approval, ...rest } = c
        return { ...rest, status: approval?.prior ?? 'running' }
      })
    }
    case 'tool_call_finished': {
      const call = event.toolCall
      if (call == null) {
        return thread
      }
      return updateCall(thread, call.id, (c) => {
        let status = toolStatus(call.status)
        // A delegation returns at once: its block runs until its sub-agent ends.
        // The sub-agent's own events (its end, a confirmation) come from
        // another goroutine and may arrive first: they keep their status and
        // result.
        const started = c.name === DELEGATE_TOOL && status === 'success' && subAgentState(call.data).state === 'running'
        const ahead = started && c.status !== 'running'
        if (started) {
          status = ahead ? c.status : 'running'
        }
        const next: ToolCall = { ...c, status }
        if (call.status !== undefined) {
          next.outcome = call.status
        }
        if (call.durationMs !== undefined) {
          next.durationMs = call.durationMs
        }
        if (call.result !== undefined && call.result !== '' && !(ahead && c.result !== undefined)) {
          next.result = call.result
        }
        // An ended sub-agent keeps its data; one awaiting a confirmation
        // gets the data that says it started.
        if (call.data != null && !(ahead && c.status !== 'awaiting')) {
          next.data = call.data
        }
        if (call.error != null) {
          next.error = { code: call.error.code, params: params(call.error.params) }
        }
        return next
      })
    }
    case 'subagent_ended':
      return subAgentEnded(thread, event)
    case 'subagent_step': {
      const step = event.step
      if (step == null || findCall(thread, (c) => c.id === step.callId) === undefined) {
        return thread
      }
      return updateCall(thread, step.callId, (c) => ({ ...c, step: step.tool ?? '' }))
    }
    case 'contaminated':
      return { ...thread, tainted: true }
    case 'notice': {
      if (event.notice == null) {
        return thread
      }
      // One notice per code: a later one replaces it.
      const code: string = event.notice.code
      const notice = { code, params: params(event.notice.params) }
      return { ...thread, notices: [...thread.notices.filter((n) => n.code !== notice.code), notice] }
    }
    case 'finished': {
      const rest: Omit<Thread, 'error'> = { ...withoutError(thread), running: false }
      if (event.error == null) {
        return rest
      }
      return { ...rest, error: { code: event.error.code, params: params(event.error.params) } }
    }
    default:
      return thread
  }
}

/** The end of a sub-agent, on its delegate block in any turn, even after the message finished. */
function subAgentEnded(thread: Thread, event: AgentEvent): Thread {
  const end = event.subAgent
  if (end == null || findCall(thread, (c) => c.id === end.callId) === undefined) {
    return thread
  }
  const code = end.error?.code
  let status: ToolStatus = end.status === 'success' ? 'success' : 'error'
  if (code !== undefined && STOP_CODES.includes(code)) {
    status = 'stopped'
  }
  const updated = updateCall(thread, end.callId, (c) => {
    const next: ToolCall = { ...c, status }
    delete next.approval
    delete next.error
    delete next.step
    if (end.result !== undefined && end.result !== '') {
      next.result = end.result
    }
    if (code !== undefined) {
      next.error = { code, params: {} }
    }
    return next
  })
  const usage = end.usage ?? []
  if (usage.length === 0) {
    return updated
  }
  return {
    ...updated,
    turns: updated.turns.map((turn) =>
      turn.toolCalls.some((c) => c.id === end.callId)
        ? { ...turn, usage: [...(turn.usage ?? []), ...usage.map((u) => ({ ...u, callId: end.callId }))] }
        : turn,
    ),
  }
}

/** Step indicator: step number (1-based), and the call running or "writing" (F1-8: the call reads as its verb). */
export function progress(thread: Thread): { step: number; running?: ToolCall; writing: boolean } {
  const turn = thread.turns.at(-1)
  if (turn?.role !== 'assistant') {
    return { step: 1, writing: false }
  }
  const running = turn.toolCalls.find((c) => c.status === 'running' || c.status === 'awaiting')
  const done = turn.toolCalls.filter((c) => c.status !== 'running' && c.status !== 'awaiting').length
  if (running !== undefined) {
    return { step: done + 1, running, writing: false }
  }
  return { step: done + 1, writing: turn.text !== '' }
}
