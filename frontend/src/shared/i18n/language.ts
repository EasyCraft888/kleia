/** Locales shipped with the interface. `en` is the source locale. */
export const LOCALES = ['en', 'fr'] as const

export type Locale = (typeof LOCALES)[number]

export const SOURCE_LOCALE: Locale = 'en'

/**
 * Language override stored in the settings: empty follows the system
 * language, otherwise one of the shipped locales.
 */
export type LanguagePreference = '' | Locale

export function isLocale(value: string): value is Locale {
  return (LOCALES as readonly string[]).includes(value)
}

/**
 * Picks the interface language: the override if any, otherwise the first
 * system language we ship (`fr-CA` → `fr`), otherwise the source locale.
 */
export function resolveLanguage(preference: LanguagePreference, systemLanguages: readonly string[]): Locale {
  if (preference !== '') {
    return preference
  }
  for (const tag of systemLanguages) {
    const base = tag.toLowerCase().split('-')[0] ?? ''
    if (isLocale(base)) {
      return base
    }
  }
  return SOURCE_LOCALE
}

/** Languages declared by the system (WebView), in order of preference. */
export function systemLanguages(): readonly string[] {
  if (typeof navigator === 'undefined') {
    return []
  }
  return navigator.languages.length > 0 ? navigator.languages : [navigator.language]
}
