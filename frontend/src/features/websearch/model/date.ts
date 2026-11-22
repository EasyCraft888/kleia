/** When a search's results came back, as a medium date and short time of the locale ("Nov 21, 2026, 9:00 AM"). */
export function formatSearchedAt(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date)
}
