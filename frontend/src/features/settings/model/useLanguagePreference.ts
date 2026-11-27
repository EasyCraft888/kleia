import { useEffect } from 'react'
import { resolveLanguage, systemLanguages } from '@/shared/i18n'
import { loadLanguagePreference, showLanguage } from '../api/language'
import { logger } from '@/shared/logging'

/**
 * Applies the language override stored in the settings. Until it is read
 * (or if it cannot be), the interface follows the system language.
 */
export function useLanguagePreference(): void {
  useEffect(() => {
    let active = true
    loadLanguagePreference()
      .then(async (preference) => {
        if (active) {
          await showLanguage(resolveLanguage(preference, systemLanguages()))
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
