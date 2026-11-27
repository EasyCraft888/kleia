import { useLinkedAccounts, type LinkedAccountsState } from '@/shared/lib/useLinkedAccounts'
import { listCalendarAccounts, turnCalendarOff, turnCalendarOn, type CalendarAccountView } from '../api/calendar'

export type CalendarAccountsState = LinkedAccountsState<CalendarAccountView>

const api = { list: listCalendarAccounts, turnOn: turnCalendarOn, turnOff: turnCalendarOff }

/**
 * The calendars of the connected email accounts; a toggle, failed or not,
 * reloads them. Leaving the section cancels a sign-in under way.
 */
export function useCalendarAccounts(): CalendarAccountsState {
  return useLinkedAccounts(api)
}
