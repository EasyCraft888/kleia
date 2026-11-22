import { Browser, Events } from '@wailsio/runtime'
import * as ChatService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice'
import type { AgentEvent, ChatState } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'

export type { AgentEvent, ChatState }

export async function openChat(id: string): Promise<ChatState> {
  return ChatService.Open(id)
}

/** Sends a message; skill, unless '', is a skill invoked from the composer. */
export async function sendMessage(id: string, text: string, skill = ''): Promise<void> {
  await ChatService.Send(id, text, skill)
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
