import { useLinkedAccounts, type LinkedAccountsState } from '@/shared/lib/useLinkedAccounts'
import { listContactsAccounts, turnContactsOff, turnContactsOn, type ContactsAccountView } from '../api/contacts'

const api = { list: listContactsAccounts, turnOn: turnContactsOn, turnOff: turnContactsOff }

/**
 * The contacts of the connected email accounts; a toggle, failed or not,
 * reloads them. Leaving the section cancels a sign-in under way.
 */
export function useContactsAccounts(): LinkedAccountsState<ContactsAccountView> {
  return useLinkedAccounts(api)
}
