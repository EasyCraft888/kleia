import { Browser } from '@wailsio/runtime'
import type {
  ContactCard,
  ContactsAccountView,
  ContactsListPage,
  ContactsSourceView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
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

export type {
  AccountFailure,
  ContactAddressView,
  ContactCard,
  ContactGroupItem,
  ContactItem,
  ContactLabeled,
  ContactsListPage,
  ContactsSourceView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'

/**
 * The enabled contacts accounts, whatever their kind, sorted by id. Rejects
 * with `contacts.no_account` when none is turned on.
 */
export async function listContactSources(): Promise<ContactsSourceView[]> {
  return (await ContactsService.Sources()) ?? []
}

/**
 * The contacts of an account (every enabled one when empty), of a group (its
 * reference from a listing) and that the text matches, sorted by name, with
 * the groups of the accounts read and the accounts that failed.
 */
export async function listContacts(account: string, group: string, text: string): Promise<ContactsListPage> {
  return ContactsService.List(account, group, text)
}

/** One contact, by its reference: everything but its notes. */
export async function getContact(ref: string): Promise<ContactCard> {
  return ContactsService.Get(ref)
}

/**
 * Opens a contact's `mailto:` or `tel:` link with the system: the mail app or
 * the phone app, never inside Kleia. Any other link is ignored.
 */
export function openContactLink(url: string): void {
  if (/^(mailto|tel):/i.test(url)) {
    void Browser.OpenURL(url)
  }
}
