/** The day a memory was saved, as a medium date of the locale ("Nov 21, 2026"). */
export function formatSavedOn(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(date)
}
