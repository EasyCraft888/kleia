import { Events } from '@wailsio/runtime'
import * as ConversationService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice'

export interface Conversation {
  id: string
  title: string
  pinned: boolean
  tainted: boolean
  /** The id of the project the conversation belongs to, "" for none (ADR 0082). */
  project: string
  updatedAt: Date
}

interface Row {
  id: string
  title: string
  pinned: boolean
  tainted: boolean
  /** Read as "" (no project) when the row lacks it. */
  project?: string
  updatedAt: string
}

function fromRow(row: Row): Conversation {
  return {
    id: row.id,
    title: row.title,
    pinned: row.pinned,
    tainted: row.tainted,
    project: row.project ?? '',
    updatedAt: new Date(row.updatedAt),
  }
}

export async function listConversations(): Promise<Conversation[]> {
  return ((await ConversationService.List()) ?? []).map(fromRow)
}

export async function searchConversations(query: string): Promise<Conversation[]> {
  return ((await ConversationService.Search(query)) ?? []).map(fromRow)
}

export async function createConversation(): Promise<Conversation> {
  return fromRow(await ConversationService.Create())
}

export async function setPinned(id: string, pinned: boolean): Promise<void> {
  await ConversationService.SetPinned(id, pinned)
}

export async function renameConversation(id: string, title: string): Promise<void> {
  await ConversationService.Rename(id, title)
}

/** Deletes a conversation for good, with its messages and attachments. */
export async function deleteConversation(id: string): Promise<void> {
  await ConversationService.Delete(id)
}

/** Calls `listener` whenever the backend changes the list. */
export function onConversationsChanged(listener: () => void): () => void {
  return Events.On('conversations:changed', listener)
}
