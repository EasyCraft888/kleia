import { describe, expect, it, vi } from 'vitest'
import { createI18n } from '@/shared/i18n'
import { errorMessage, toAppError, untyped } from './appError'

describe('toAppError', () => {
  it('reads the cause of a failed binding call', () => {
    const error = new Error('agent.turn_limit max=3', { cause: { code: 'agent.turn_limit', params: { max: '3' } } })
    expect(toAppError(error)).toEqual({ code: 'agent.turn_limit', params: { max: '3' } })
  })

  it('reads a payload from an event', () => {
    expect(toAppError({ code: 'cancelled' })).toEqual({ code: 'cancelled', params: {} })
  })

  it('treats anything else as internal', () => {
    expect(toAppError(new Error('boom'))).toEqual({ code: 'internal', params: {} })
    expect(toAppError('text')).toEqual({ code: 'internal', params: {} })
  })
})

describe('errorMessage', () => {
  const i18n = createI18n('fr')
  const translator = { t: (key: string, params: Record<string, string>) => untyped(i18n.t)(key, params), exists: (key: string) => i18n.exists(key) }

  it('interpolates the parameters in the active locale', () => {
    expect(errorMessage(translator, { code: 'agent.turn_limit', params: { max: '3' } })).toBe(
      "L'assistant s'est arrêté après 3 étapes sans réponse finale.",
    )
  })

  it('shows a generic message with an unknown code, and logs it', () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    expect(errorMessage(translator, { code: 'plugin.exploded', params: {} })).toBe(
      'Erreur inattendue (plugin.exploded).',
    )
    expect(log).toHaveBeenCalledOnce()
    log.mockRestore()
  })
})
