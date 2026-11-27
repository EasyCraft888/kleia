import type { CalendarAccountView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as CalendarService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/calendarservice'

export type { CalendarAccountView }

/** The connected Gmail and Outlook accounts, and whether the calendar of each is on. */
export async function listCalendarAccounts(): Promise<CalendarAccountView[]> {
  return (await CalendarService.Accounts()) ?? []
}

/**
 * Turns the calendar of an email account on: a sign-in in the browser with the
 * calendar scopes only. Cancelling the returned promise cancels the sign-in.
 */
export function turnCalendarOn(mailAccount: string): Promise<void> & { cancel?: () => void } {
  return CalendarService.TurnOn(mailAccount)
}

/** Turns the calendar of an email account off: the calendar account and its token are deleted. */
export async function turnCalendarOff(mailAccount: string): Promise<void> {
  await CalendarService.TurnOff(mailAccount)
}
