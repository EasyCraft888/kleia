import { useCallback } from 'react'
import { useTranslation } from '@/shared/i18n'
import { errorMessage, toAppError, untyped, type Translator } from './appError'

/** Returns a function giving the message of any error in the active locale. */
export function useErrorMessage(): (error: unknown) => string {
  const { i18n } = useTranslation()
  return useCallback(
    (error: unknown) => {
      const translator: Translator = {
        t: (key, params) => untyped(i18n.t)(key, params),
        exists: (key) => i18n.exists(key),
        locale: i18n.language,
      }
      return errorMessage(translator, toAppError(error))
    },
    [i18n],
  )
}
