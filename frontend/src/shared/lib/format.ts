// Locale-aware formats (ADR 0010): numbers, amounts and dates always go
// through Intl in the active locale.

const DAY = 24 * 60 * 60 * 1000

function startOfDay(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

/**
 * Time or relative day of a list entry: "09:20" today, "yesterday" / "hier",
 * a short weekday within the week ("Mon" / "lun."), otherwise a short date.
 */
export function formatListDate(date: Date, now: Date, locale: string): string {
  const days = Math.round((startOfDay(now) - startOfDay(date)) / DAY)
  if (days <= 0) {
    return formatTime(date, locale)
  }
  if (days === 1) {
    return new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }).format(-1, 'day')
  }
  if (days < 7) {
    return new Intl.DateTimeFormat(locale, { weekday: 'short' }).format(date)
  }
  return new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short' }).format(date)
}

/** "09:20", 24-hour clock. */
export function formatTime(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(date)
}

/** "18.4k" / "18,4 k": compact count (tokens). */
export function formatCompact(n: number, locale: string): string {
  return new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 }).format(n)
}

/** "€0.21" / "0,21 €". */
export function formatAmount(amount: number, currency: string, locale: string): string {
  return new Intl.NumberFormat(locale, { style: 'currency', currency, minimumFractionDigits: 2 }).format(amount)
}

/** "0.4 s" / "0,4 s". */
export function formatSeconds(ms: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: 'second',
    unitDisplay: 'narrow',
    minimumFractionDigits: 1,
    maximumFractionDigits: 1,
  })
    .format(ms / 1000)
    .replace(/(\d)s$/, '$1 s')
}

const BYTE_UNITS = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'] as const

/**
 * "1.8 GB" / "1,8 Go". `binary`: units of 1024 (a MB is 1,048,576 bytes), as
 * the attachment limits of the settings are written: 33554432 is "32 MB".
 */
export function formatBytes(bytes: number, locale: string, { binary = false }: { binary?: boolean } = {}): string {
  const step = binary ? 1024 : 1000
  let value = bytes
  let unit = 0
  while (value >= step && unit < BYTE_UNITS.length - 1) {
    value /= step
    unit++
  }
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: BYTE_UNITS[unit],
    unitDisplay: 'short',
    maximumFractionDigits: 1,
  }).format(value)
}

/** "Nov 20, 2026" / "20 nov. 2026". */
export function formatDate(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(date)
}

/**
 * "Nov 20, 2026, 09:00" / "20 nov. 2026, 09:00": a date and its time in the
 * order and with the separator of the locale, 24-hour clock.
 */
export function formatDateTime(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', hourCycle: 'h23' }).format(date)
}

/** A length in seconds as a clock: "3:05", "1:02:09". */
export function formatDuration(seconds: number): string {
  const total = Math.max(0, Math.round(seconds))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = String(total % 60).padStart(2, '0')
  return h > 0 ? `${String(h)}:${String(m).padStart(2, '0')}:${s}` : `${String(m)}:${s}`
}
