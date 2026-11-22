import type {
  AccountFailure,
  EmailAddress,
  EmailAttachment,
  InboxItem,
  InboxPage,
  MessageView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as EmailService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/emailservice'

export type { AccountFailure, EmailAddress, EmailAttachment, InboxItem, InboxPage, MessageView }

/** How many messages the panel lists, in total after the merge (E10-4). */
export const INBOX_LIMIT = 50

/**
 * The newest messages of every enabled account, merged newest first, and
 * the accounts that failed. Rejects with `email.no_account` when no account
 * is configured.
 */
export async function listInbox(limit: number): Promise<InboxPage> {
  return EmailService.List(limit)
}

/** A message, by the id the inbox gave it. Reading it never marks it read. */
export async function getMessage(id: string): Promise<MessageView> {
  return EmailService.Get(id)
}
