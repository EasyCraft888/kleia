import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { parseScratchpad, scratchpadResultViews } from './scratchpadView'

const create = vi.hoisted(() => vi.fn())
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/notesservice', () => ({ Create: create }))

const pad = { content: '3/10 emails done', updated: '2026-11-22T09:00:00Z', size: 16 }

describe('the result view of the scratchpad tools', () => {
  it('refuses other data', () => {
    expect(parseScratchpad(null)).toBeUndefined()
    expect(parseScratchpad({ content: 'x', updated: 3, size: 1 })).toBeUndefined()
    expect(scratchpadResultViews({ onOpen: vi.fn() })['scratchpad.read']?.({})).toBeNull()
  })

  it('shows a failed save, translated, and offers it again', async () => {
    create.mockRejectedValueOnce(new Error('notes.invalid', { cause: JSON.stringify({ code: 'notes.invalid' }) }))
    const onOpen = vi.fn()
    const view = scratchpadResultViews({ onOpen })['scratchpad.write']
    renderInLocale(<>{view?.(pad)}</>, 'fr')
    expect(screen.getByText('Brouillon de travail · 16 octets')).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Enregistrer comme note' }))
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('Cette note est invalide')
    })
    expect(onOpen).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Enregistrer comme note' })).toBeEnabled()
  })

  it('opens the saved note again from its button', async () => {
    create.mockResolvedValueOnce({
      id: 'n7',
      title: 't',
      created: pad.updated,
      updated: pad.updated,
      body: pad.content,
    })
    const onOpen = vi.fn()
    renderInLocale(<>{scratchpadResultViews({ onOpen })['scratchpad.read']?.(pad)}</>, 'en')
    await userEvent.click(screen.getByRole('button', { name: 'Save as note' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Open' }))
    expect(onOpen.mock.calls).toEqual([['n7'], ['n7']])
  })
})
