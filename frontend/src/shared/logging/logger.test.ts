import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { logger, setSilenced } from './logger'

const levels = ['debug', 'info', 'warn', 'error'] as const

describe('logger', () => {
  const spies = {
    debug: vi.spyOn(console, 'debug'),
    info: vi.spyOn(console, 'info'),
    warn: vi.spyOn(console, 'warn'),
    error: vi.spyOn(console, 'error'),
  }

  beforeEach(() => {
    for (const spy of Object.values(spies)) {
      spy.mockImplementation(() => undefined)
    }
    setSilenced(false)
  })
  afterEach(() => {
    setSilenced(false)
    vi.clearAllMocks()
  })

  it.each(levels)('writes %s to the console when not silenced', (level) => {
    logger[level]('a', 1)
    expect(spies[level]).toHaveBeenCalledWith('a', 1)
  })

  it.each(levels)('writes nothing at %s when silenced', (level) => {
    setSilenced(true)
    logger[level]('a')
    expect(spies[level]).not.toHaveBeenCalled()
  })

  it('writes again once un-silenced', () => {
    setSilenced(true)
    logger.error('hidden')
    setSilenced(false)
    logger.error('shown')
    expect(spies.error).toHaveBeenCalledTimes(1)
    expect(spies.error).toHaveBeenCalledWith('shown')
  })
})
