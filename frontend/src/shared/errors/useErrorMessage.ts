import { useCallback } from 'react'
import { useTranslation } from '@/shared/i18n'
import { errorMessage, toAppError, translatorOf } from './appError'

/** Returns a function giving the message of any error in the active locale. */
export function useErrorMessage(): (error: unknown) => string {
  const { i18n } = useTranslation()
  return useCallback((error: unknown) => errorMessage(translatorOf(i18n), toAppError(error)), [i18n])
}
