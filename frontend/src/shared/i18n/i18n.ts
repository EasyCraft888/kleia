import i18next, { type i18n as I18n } from 'i18next'
import { initReactI18next } from 'react-i18next'
import { resolveLanguage, SOURCE_LOCALE, systemLanguages, type Locale } from './language'
import en from './locales/en.json'
import fr from './locales/fr.json'

export const resources = {
  en: { translation: en },
  fr: { translation: fr },
} as const

/**
 * Creates an i18next instance in the given locale. A key missing from a
 * translation falls back to the source locale (`en`).
 */
export function createI18n(lng: Locale): I18n {
  const instance = i18next.createInstance()
  void instance.use(initReactI18next).init({
    lng,
    fallbackLng: SOURCE_LOCALE,
    resources,
    initAsync: false,
    // React already escapes rendered values.
    interpolation: { escapeValue: false },
    returnNull: false,
    // Error codes use underscores (agent.turn_limit): "_" is not a context
    // separator. Plurals keep the default suffixes (_one, _other).
    contextSeparator: '§',
  })
  return instance
}

/** Instance used by the application, started in the system language. */
export const i18n = createI18n(resolveLanguage('', systemLanguages()))

/** Switches the application language and the document's `lang`. */
export async function changeLanguage(lng: Locale): Promise<void> {
  await i18n.changeLanguage(lng)
  if (typeof document !== 'undefined') {
    document.documentElement.lang = lng
  }
}
