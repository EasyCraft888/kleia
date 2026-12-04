import type { i18n as I18n } from 'i18next'
import { exportConversation as saveMarkdown, openChat } from '../api/chat'
import { conversationMarkdown } from './export'
import { fromState } from './thread'

/**
 * Exports the conversation id as Markdown (F1-9): its saved turns, in the
 * language of the interface, saved where the user chooses, under name (the
 * title it shows). It rejects with the backend's error when the file was
 * not written; a cancelled dialog resolves.
 */
export async function exportConversation(id: string, name: string, i18n: I18n): Promise<void> {
  const thread = fromState(await openChat(id))
  await saveMarkdown(id, name, conversationMarkdown(thread.title ?? '', thread.turns, i18n))
}
