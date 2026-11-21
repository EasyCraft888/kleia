import * as PreferencesService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice'
import { isLocale, type LanguagePreference } from '@/shared/i18n'

/** Reads the language override stored in the settings. */
export async function loadLanguagePreference(): Promise<LanguagePreference> {
  const value = await PreferencesService.Language()
  return isLocale(value) ? value : ''
}

/** Stores the language override ("" follows the system language). */
export async function saveLanguagePreference(preference: LanguagePreference): Promise<void> {
  await PreferencesService.SetLanguage(preference)
}
