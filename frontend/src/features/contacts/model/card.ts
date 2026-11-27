import type { ContactAddressView } from '../api/contacts'

/**
 * The `mailto:` link of an email address: the address is one component, so
 * a `?`, `&` or `#` it holds is encoded and cannot add headers (`?bcc=`)
 * to the message; its `@` stays readable.
 */
export function mailtoHref(address: string): string {
  return `mailto:${encodeURIComponent(address.trim()).replace(/%40/g, '@')}`
}

/** The `tel:` link of a phone number: its digits, a leading + kept. */
export function telHref(number: string): string {
  const trimmed = number.trim()
  return `tel:${trimmed.startsWith('+') ? '+' : ''}${trimmed.replace(/[^\d]/g, '')}`
}

/**
 * A birthday as the user reads it: `YYYY-MM-DD` with its year, `--MM-DD`
 * without; anything else as written.
 */
export function formatBirthday(birthday: string, language: string): string {
  const full = /^(\d{4})-(\d{2})-(\d{2})$/.exec(birthday)
  const partial = /^--(\d{2})-(\d{2})$/.exec(birthday)
  if (full !== null) {
    const [, y, m, d] = full
    return new Intl.DateTimeFormat(language, { dateStyle: 'long', timeZone: 'UTC' }).format(
      new Date(Date.UTC(Number(y), Number(m) - 1, Number(d))),
    )
  }
  if (partial !== null) {
    const [, m, d] = partial
    return new Intl.DateTimeFormat(language, { month: 'long', day: 'numeric', timeZone: 'UTC' }).format(
      new Date(Date.UTC(2000, Number(m) - 1, Number(d))),
    )
  }
  return birthday
}

/** The lines of a postal address: street, postal code and city, region, country. */
export function addressLines(a: ContactAddressView): string[] {
  return [a.street, [a.postalCode, a.city].filter((s) => s !== '').join(' '), a.region, a.country].filter(
    (s) => s !== '',
  )
}
