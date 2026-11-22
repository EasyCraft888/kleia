import { Browser, Events } from '@wailsio/runtime'
import * as ChatService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice'
import type {
  AgentEvent,
  AttachmentInfo,
  ChatState,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'

export type { AgentEvent, AttachmentInfo, ChatState }

export async function openChat(id: string): Promise<ChatState> {
  return ChatService.Open(id)
}

/** Sends a message with the attachments registered under `attachments`, in that order (E17-2). */
export async function sendMessage(id: string, text: string, attachments: string[] = []): Promise<void> {
  await ChatService.Send(id, text, attachments)
}

/** Registers files the user picked or dropped, by path; one refused file refuses them all. */
export async function attachPaths(paths: string[]): Promise<AttachmentInfo[]> {
  return (await ChatService.AttachPaths(paths)) ?? []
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
