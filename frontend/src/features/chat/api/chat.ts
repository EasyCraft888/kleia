import { Browser, Events } from '@wailsio/runtime'
import * as ChatService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice'
import type {
  AgentEvent,
  AttachmentInfo,
  AttachmentRef,
  AttachResult,
  ChatState,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as ModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice'

export type { AgentEvent, AttachmentInfo, AttachmentRef, AttachResult, ChatState }

export async function openChat(id: string): Promise<ChatState> {
  return ChatService.Open(id)
}

/**
 * Sends a message with its registered attachments, in that order (E17-2):
 * each by its id and its file name, as the same bytes may be attached as two
 * files (E17-8).
 */
export async function sendMessage(id: string, text: string, attachments: AttachmentRef[] = []): Promise<void> {
  await ChatService.Send(id, text, attachments)
}

/**
 * Registers files dropped on the window, by path, one by one: each result is
 * the attachment or the code of its refusal. `accepted` are the ids the
 * message already holds; they count toward its limits.
 */
export async function attachPaths(paths: string[], accepted: string[] = []): Promise<AttachResult[]> {
  return (await ChatService.AttachPaths(paths, accepted)) ?? []
}

/**
 * Opens the native file dialog (multiple selection) and registers the files
 * picked, one by one, as `attachPaths` does (E17-4). `batch` names the call in
 * the `onPicking` event sent once the dialog closes. Cancelled: no result.
 */
export async function pickFiles(batch: string, accepted: string[]): Promise<AttachResult[]> {
  return (await ChatService.PickFiles(batch, accepted)) ?? []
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
  const model = await ModelService.Selection(conversationId ?? '')
  return model === null ? undefined : (model.capabilities.reads ?? [])
}

/** Registers bytes the interface holds (a paste); the content decides the media type, not `mediaType`. */
export async function attachBytes(name: string, mediaType: string, data: Uint8Array): Promise<AttachmentInfo> {
  return ChatService.AttachBytes(name, mediaType, toBase64(data))
}

/** Wails sends bytes as base64. */
function toBase64(data: Uint8Array): string {
  let binary = ''
  const chunk = 0x8000
  for (let i = 0; i < data.length; i += chunk) {
    binary += String.fromCharCode(...data.subarray(i, i + chunk))
  }
  return btoa(binary)
}

/** URL of an attachment's bytes, served by Kleia's local asset handler, by id. */
export function attachmentUrl(id: string, name?: string): string {
  const url = `/attachments/${encodeURIComponent(id)}`
  return name === undefined ? url : `${url}?name=${encodeURIComponent(name)}`
}

export async function cancelChat(id: string): Promise<boolean> {
  return ChatService.Cancel(id)
}

/** Streams the agent events of every conversation. */
export function onAgentEvent(listener: (event: AgentEvent) => void): () => void {
  return Events.On('agent:event', (event) => {
    listener(event.data)
  })
}

/** Opens a link of an answer in the system browser, never in the app. */
export function openExternal(url: string): void {
  void Browser.OpenURL(url)
}

/** The conversation was saved (end of a request): costs are known. */
export function onConversationSaved(listener: () => void): () => void {
  return Events.On('conversations:changed', listener)
}
