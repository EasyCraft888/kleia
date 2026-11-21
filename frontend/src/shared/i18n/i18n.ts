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
 * translation falls back to the source locale (`en`). Only the application
 * instance is global (used by components without a provider); others are
 * given through an I18nextProvider (tests).
 */
export function createI18n(lng: Locale, global = false): I18n {
  const instance = i18next.createInstance()
  if (global) {
    instance.use(initReactI18next)
  }
  void instance.init({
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
export const i18n = createI18n(resolveLanguage('', systemLanguages()), true)

/** Switches the application language and the document's `lang`. */
export async function changeLanguage(lng: Locale): Promise<void> {
  await i18n.changeLanguage(lng)
  if (typeof document !== 'undefined') {
    document.documentElement.lang = lng
  }
}
