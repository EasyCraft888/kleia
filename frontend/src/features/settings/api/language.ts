import * as PreferencesService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice'
import { changeLanguage, isLocale, type LanguagePreference, type Locale } from '@/shared/i18n'

/** Reads the language override stored in the settings. */
export async function loadLanguagePreference(): Promise<LanguagePreference> {
  const value = await PreferencesService.Language()
  return isLocale(value) ? value : ''
}

/** Stores the language override ("" follows the system language). */
export async function saveLanguagePreference(preference: LanguagePreference): Promise<void> {
  await PreferencesService.SetLanguage(preference)
}

/**
 * Shows the interface in the locale and tells the backend, which writes in
 * it what a model says to the user (the summary of a command, ADR 0070).
 */
export async function showLanguage(locale: Locale): Promise<void> {
  await changeLanguage(locale)
  await PreferencesService.SetShownLanguage(locale)
}
