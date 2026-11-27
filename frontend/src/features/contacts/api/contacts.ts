import type { ContactsAccountView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as ContactsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/contactsservice'

export type { ContactsAccountView }

/** The connected Gmail and Outlook accounts, and whether the contacts of each are on. */
export async function listContactsAccounts(): Promise<ContactsAccountView[]> {
  return (await ContactsService.Accounts()) ?? []
}

/**
 * Turns the contacts of an email account on: a sign-in in the browser with the
 * contacts scopes only. Cancelling the returned promise cancels the sign-in.
 */
export function turnContactsOn(mailAccount: string): Promise<void> & { cancel?: () => void } {
  return ContactsService.TurnOn(mailAccount)
}

/** Turns the contacts of an email account off: the contacts account and its token are deleted. */
export async function turnContactsOff(mailAccount: string): Promise<void> {
  await ContactsService.TurnOff(mailAccount)
}
