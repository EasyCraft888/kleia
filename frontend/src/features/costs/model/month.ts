// Months and days travel as "YYYY-MM" and "YYYY-MM-DD" strings from the
// backend: the interface never reads its own clock. They are turned into
// UTC dates only to be formatted by Intl.

function parts(value: string): [number, number, number] {
  const [y = 0, m = 1, d = 1] = value.split('-').map(Number)
  return [y, m, d]
}

function utc(value: string): Date {
  const [y, m, d] = parts(value)
  return new Date(Date.UTC(y, m - 1, d))
}

/** The month `delta` months away from `month`, "YYYY-MM". */
export function shiftMonth(month: string, delta: number): string {
  const [y, m] = parts(month)
  const d = new Date(Date.UTC(y, m - 1 + delta, 1))
  return `${String(d.getUTCFullYear())}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`
}

/** "November 2026" / "novembre 2026". */
export function formatMonth(month: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(utc(month))
}

/** "Nov" / "nov.". */
export function formatShortMonth(month: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { month: 'short', timeZone: 'UTC' }).format(utc(month))
}

/** "November 21" / "21 novembre". */
export function formatDay(day: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { month: 'long', day: 'numeric', timeZone: 'UTC' }).format(utc(day))
}

/**
 * "80%" / "80 %", rounded down: a budget at 99.75% reads "99%", never "100%"
 * while it is not exceeded. The epsilon absorbs float noise (0.29 * 100).
 */
export function formatPercent(ratio: number, locale: string): string {
  const floored = Math.floor(ratio * 100 + 1e-9) / 100
  return new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0 }).format(floored)
}

/** "1,200" / "1 200". */
export function formatCount(n: number, locale: string): string {
  return new Intl.NumberFormat(locale).format(n)
}
