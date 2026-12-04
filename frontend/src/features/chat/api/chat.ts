import { Browser, Events } from '@wailsio/runtime'
import * as ChatService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice'
import * as ConversationService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice'
import type {
  AgentEvent,
  AttachmentInfo,
  AttachmentRef,
  AttachResult,
  ChatState,
  MessageEstimate,
  SummaryEstimate,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import { Code } from '@/bindings/github.com/easycraft/kleia/internal/errcode/models'
import * as ModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice'
import { toBase64 } from '@/shared/lib/base64'

export type { AgentEvent, AttachmentInfo, AttachmentRef, AttachResult, ChatState, MessageEstimate, SummaryEstimate }

export async function openChat(id: string): Promise<ChatState> {
  return ChatService.Open(id)
}

/**
 * Sends a message with its registered attachments, in that order (E17-2):
 * each by its id and its file name, as the same bytes may be attached as two
 * files (E17-8). skill, unless '', is a skill invoked from the composer
 * (E18-8).
 */
export async function sendMessage(
  id: string,
  text: string,
  attachments: AttachmentRef[] = [],
  skill = '',
): Promise<void> {
  await ChatService.Send(id, text, skill, attachments)
}

/**
 * Opens the native file dialog (multiple selection) and registers the files
 * picked, one by one, in order (E17-4): each result is the attachment or the
 * code of its refusal. `accepted` are the ids the message already holds; they
 * count toward its limits. `batch` names the call in the `onPicking` event
 * sent once the dialog closes. Cancelled: no result.
 */
export async function pickFiles(batch: string, accepted: string[]): Promise<AttachResult[]> {
  return (await ChatService.PickFiles(batch, accepted)) ?? []
}

/**
 * Registers the files of a drop on the chat (E17-5), named by the handle of
 * its `onDropped` event, as `pickFiles` does, against the `accepted` ids. Kleia
 * does not hand the paths back to the page; a drop is claimed once.
 */
export async function attachDropped(drop: string, accepted: string[]): Promise<AttachResult[]> {
  return (await ChatService.AttachDropped(drop, accepted)) ?? []
}

/**
 * Opens a copy of an attachment, under its original name, with the system's
 * default application (E17-7).
 */
export async function openAttachment(conversationId: string, id: string): Promise<void> {
  await ChatService.OpenAttachment(conversationId, id)
}

/**
 * Asks where to save an attachment of the conversation, in the native
 * dialog, and writes it there; cancelled: nothing.
 */
export async function saveAttachment(conversationId: string, id: string): Promise<void> {
  await ChatService.SaveAttachment(conversationId, id)
}

/**
 * Frees an attachment removed from the composer before sending, by its id and
 * its file name: its bytes are deleted once no other file holds them.
 */
export async function removeAttachment(id: string, name: string): Promise<void> {
  await ChatService.RemoveAttachment(id, name)
}

/**
 * Estimates the summary of a registered text over the text budget (E17-9):
 * the model that would make it (the local one when configured, the
 * conversation's when `selected`), its calls, tokens and cost. Nothing is
 * sent. `conversationId` is '' before the first message.
 */
export async function estimateSummary(
  conversationId: string,
  id: string,
  name: string,
  selected = false,
): Promise<SummaryEstimate> {
  return ChatService.EstimateSummary(conversationId, id, name, selected)
}

/**
 * Estimates the message being written with its registered attachments, as
 * `sendMessage` would send them (E17-15), for the conversation ('' before its
 * first message) and its model: the tokens of each attachment and of the
 * message, its input cost, and whether it may exceed the context window.
 * Nothing is sent.
 */
export async function estimateMessage(
  conversationId: string,
  text: string,
  attachments: AttachmentRef[],
): Promise<MessageEstimate> {
  return ChatService.EstimateMessage(conversationId, text, attachments)
}

/**
 * Starts the summary the user confirmed; its progress comes through
 * `onSummary`. `selected`: by the conversation's model, not the local one
 * (the retry after the local model failed).
 */
export async function summarize(conversationId: string, id: string, name: string, selected = false): Promise<void> {
  await ChatService.Summarize(conversationId, id, name, selected)
}

/** Stops the summary being made of a file. */
export async function cancelSummary(id: string, name: string): Promise<boolean> {
  return ChatService.CancelSummary(id, name)
}

/** A step of a summary being made, by file (id and name). */
export type SummaryProgress =
  | { id: string; name: string; state: 'running'; done: number; total: number }
  | { id: string; name: string; state: 'done'; chunks: number }
  | { id: string; name: string; state: 'cancelled' }
  | { id: string; name: string; state: 'failed'; error: unknown }

function asSummary(data: unknown): SummaryProgress | undefined {
  if (typeof data !== 'object' || data === null) {
    return undefined
  }
  const { id, name, state, done, total, derived, error } = data as Record<string, unknown>
  if (typeof id !== 'string' || typeof name !== 'string') {
    return undefined
  }
  switch (state) {
    case 'running':
      return {
        id,
        name,
        state,
        done: typeof done === 'number' ? done : 0,
        total: typeof total === 'number' ? total : 0,
      }
    case 'done': {
      const chunks =
        typeof derived === 'object' && derived !== null ? (derived as Record<string, unknown>)['chunks'] : undefined
      return { id, name, state, chunks: typeof chunks === 'number' ? chunks : 0 }
    }
    case 'cancelled':
      return { id, name, state }
    case 'failed':
      return { id, name, state, error }
    default:
      return undefined
  }
}

/** Calls `listener` at each step of the summaries being made. */
export function onSummary(listener: (progress: SummaryProgress) => void): () => void {
  return Events.On('attachments:summary', (event) => {
    const progress = asSummary(event.data)
    if (progress !== undefined) {
      listener(progress)
    }
  })
}

/** The files picked in a `pickFiles` call, before they are registered. */
export interface Picking {
  batch: string
  names: string[]
}

function asPicking(data: unknown): Picking | undefined {
  if (typeof data !== 'object' || data === null) {
    return undefined
  }
  const { batch, names } = data as Record<string, unknown>
  if (typeof batch !== 'string' || !Array.isArray(names) || !names.every((n) => typeof n === 'string')) {
    return undefined
  }
  return { batch, names }
}

/** Calls `listener` once the user has picked files in the dialog of a `pickFiles` call. */
export function onPicking(listener: (picking: Picking) => void): () => void {
  return Events.On('attachments:picking', (event) => {
    const picking = asPicking(event.data)
    if (picking !== undefined) {
      listener(picking)
    }
  })
}

/**
 * Kinds the selected model of a conversation reads natively (E17-3);
 * `undefined` when no model is configured. A new conversation: the default
 * model.
 */
export async function modelReads(conversationId: string | undefined): Promise<string[] | undefined> {
  return (await selectedModel(conversationId))?.reads
}

/** The selected model of a conversation: its identity ("provider/model") and the kinds it reads natively. */
export interface SelectedModel {
  key: string
  reads: string[]
}

/**
 * The selected model of a conversation, as `modelReads`, with its identity:
 * the composer estimates the message again when it changes (E17-15);
 * `null` when no model is configured, which disables Send (F1-5).
 */
export async function selectedModel(conversationId: string | undefined): Promise<SelectedModel | null> {
  const model = await ModelService.Selection(conversationId ?? '')
  return model === null ? null : { key: `${model.provider}/${model.model}`, reads: model.capabilities.reads ?? [] }
}

/**
 * Registers bytes the interface holds, a paste (E17-6), under `name`, against
 * the `accepted` ids the message already holds, as `pickFiles` does: the
 * result is the attachment or the code of its refusal. The content decides
 * the media type, not `mediaType`.
 */
export async function attachBytes(
  name: string,
  mediaType: string,
  data: Uint8Array,
  accepted: string[],
): Promise<AttachResult> {
  return ChatService.AttachBytes(name, mediaType, toBase64(data), accepted)
}

/** The outcome of a pasted file the page could not read: attachment.unreadable. */
export function unreadableFile(name: string): AttachResult {
  return { name, error: { code: Code.AttachmentUnreadable, params: { name } } }
}

/**
 * The outcome of a pasted file over the per-file limit, refused before the
 * page reads it: attachment.too_large.
 */
export function tooLargeFile(name: string, size: number, limit: number): AttachResult {
  return { name, error: { code: Code.AttachmentTooLarge, params: { name, size: String(size), limit: String(limit) } } }
}

/** The attachment settings the composer applies itself (E17-6). */
export interface ComposerLimits {
  /** Above this length, in characters, a pasted text is attached as a text file. */
  pasteTextChars: number
  /** The largest file, in bytes: a larger pasted file is not read. */
  maxFileBytes: number
  /** All the files of a message together, in bytes. */
  maxMessageBytes: number
  /** The longest audio, in seconds: a dictation stops by itself there (E17-14); 0 when not known. */
  maxAudioSeconds: number
}

export async function attachmentLimits(): Promise<ComposerLimits> {
  return ChatService.AttachmentLimits()
}

/**
 * Text of a stored text attachment, decoded in the charset it was served
 * with (UTF-16 and Windows-1252 files are kept as their bytes). Read from
 * Kleia's local asset handler, never from the network.
 */
export async function readAttachmentText(id: string): Promise<string> {
  const response = await fetch(attachmentUrl(id))
  if (!response.ok) {
    throw new Error('files.not_found', { cause: JSON.stringify({ code: 'files.not_found' }) })
  }
  const charset = /charset=([\w-]+)/i.exec(response.headers.get('content-type') ?? '')?.[1] ?? 'utf-8'
  return new TextDecoder(charset).decode(await response.arrayBuffer())
}

/** URL of an attachment's bytes, served by Kleia's local asset handler, by id. */
export function attachmentUrl(id: string, name?: string): string {
  const url = `/attachments/${encodeURIComponent(id)}`
  return name === undefined ? url : `${url}?name=${encodeURIComponent(name)}`
}

export async function cancelChat(id: string): Promise<boolean> {
  return ChatService.Cancel(id)
}

/** Resumes the failed last turn of the conversation (ADR 0089): Retry, or Continue after the turn limit. */
export async function resumeChat(id: string): Promise<void> {
  await ChatService.Resume(id)
}

/**
 * Sends again, with a new text, the user's message at `index` in the stored
 * history (ADR 0090): everything after it is replaced by the new answer.
 */
export async function editMessage(id: string, index: number, text: string): Promise<void> {
  await ChatService.Edit(id, index, text)
}

/**
 * Copies the conversation up to the end of the answer at `index` in the
 * stored history, under `title` (ADR 0091), and returns the id of the copy.
 */
export async function forkConversation(id: string, index: number, title: string): Promise<string> {
  return (await ConversationService.Fork(id, index, title)).id
}

/** Cancels the sub-agent a delegate call started, alone (E37-4); false once it ended. */
export async function cancelSubAgent(conversation: string, callId: string): Promise<boolean> {
  return ChatService.CancelSubAgent(conversation, callId)
}

/** Streams the agent events of every conversation. */
export function onAgentEvent(listener: (event: AgentEvent) => void): () => void {
  return Events.On('agent:event', (event) => {
    listener(event.data)
  })
}

/** Opens a link of an answer in the system browser, never in the app. */
export function openExternal(url: string): void {
  // Only web and mail links leave the app: an answer or an attachment is
  // untrusted text, whatever the reader already filtered.
  if (/^(https?:|mailto:)/i.test(url)) {
    void Browser.OpenURL(url)
  }
}

/** The conversation was saved (end of a request): costs are known. */
export function onConversationSaved(listener: () => void): () => void {
  return Events.On('conversations:changed', listener)
}

/** Files dropped on the chat, before they are registered: the handle to claim them, and their names. */
export interface Dropped {
  drop: string
  names: string[]
}

function asDropped(data: unknown): Dropped | undefined {
  if (typeof data !== 'object' || data === null) {
    return undefined
  }
  const { drop, names } = data as Record<string, unknown>
  if (typeof drop !== 'string' || !Array.isArray(names) || !names.every((n) => typeof n === 'string')) {
    return undefined
  }
  return { drop, names }
}

/** Calls `listener` when files are dropped on the chat (E17-5); `attachDropped` claims them. */
export function onDropped(listener: (dropped: Dropped) => void): () => void {
  return Events.On('attachments:dropped', (event) => {
    const dropped = asDropped(event.data)
    if (dropped !== undefined) {
      listener(dropped)
    }
  })
}

/**
 * Saves a conversation as the Markdown the interface rendered (F1-9): Kleia
 * asks where in the native save dialog, proposing name, and writes the file
 * through the security core. A cancelled dialog resolves with nothing.
 */
export async function exportConversation(id: string, name: string, markdown: string): Promise<void> {
  await ChatService.Export(id, name, markdown)
}
