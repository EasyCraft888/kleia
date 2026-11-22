import { useEffect } from 'react'
import { changeLanguage, resolveLanguage, systemLanguages } from '@/shared/i18n'
import { loadLanguagePreference } from '../api/language'
import { logger } from '@/shared/logging'

/**
 * Applies the language override stored in the settings. Until it is read
 * (or if it cannot be), the interface follows the system language.
 */
export function useLanguagePreference(): void {
  useEffect(() => {
    let active = true
    loadLanguagePreference()
      .then((preference) => {
        if (active) {
          void changeLanguage(resolveLanguage(preference, systemLanguages()))
        }
      })
      .catch((error: unknown) => {
        logger.warn('settings: language preference unavailable', error)
      })
    return () => {
      active = false
    }
  }, [])
}
