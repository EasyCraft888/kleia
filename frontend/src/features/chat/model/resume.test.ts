import { describe, expect, it } from 'vitest'
import { resumeAction } from './resume'

describe('resumeAction', () => {
  it('continues after the turn limit', () => {
    expect(resumeAction('agent.turn_limit')).toBe('continue')
  })

  it('offers nothing for a refused key or an unknown model', () => {
    expect(resumeAction('model.unauthorized')).toBeUndefined()
    expect(resumeAction('model.not_found')).toBeUndefined()
  })

  it('retries any other cause, unknown codes included', () => {
    for (const code of [
      'model.failed',
      'model.unreachable',
      'model.rate_limited',
      'model.context_too_long',
      'cancelled',
      'internal',
      'model.newer_code',
    ]) {
      expect(resumeAction(code)).toBe('retry')
    }
  })
})
