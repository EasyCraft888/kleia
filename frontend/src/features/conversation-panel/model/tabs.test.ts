import { afterEach, describe, expect, it, vi } from 'vitest'
import { loadLastTab, saveLastTab } from './tabs'

describe('last tab of the conversation panel', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    window.localStorage.clear()
  })

  it('is remembered', () => {
    expect(saveLastTab('permissions')).toBe('permissions')
    expect(loadLastTab()).toBe('permissions')
  })

  it('opens on the files tab without a valid choice', () => {
    expect(loadLastTab()).toBe('files')
    window.localStorage.setItem('kleia.conversationPanel.tab', 'nope')
    expect(loadLastTab()).toBe('files')
    expect(saveLastTab('nope')).toBeUndefined()
  })

  it('survives a storage that throws', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied')
    })
    expect(saveLastTab('sources')).toBe('sources')
    expect(loadLastTab()).toBe('files')
  })
})
