import { screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { WebSearchHistory } from './WebSearchHistory'

const backend = vi.hoisted(() => ({
  History: vi.fn<() => Promise<{ enabled: boolean; entries: unknown[] | null }>>(),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/websearchservice', () => backend)

const noop = () => undefined

describe('WebSearchHistory', () => {
  beforeEach(() => {
    backend.History.mockReset()
  })

  it('with the module off and no entries, shows the notice and not the empty state', async () => {
    backend.History.mockResolvedValue({ enabled: false, entries: null })
    renderInLocale(<WebSearchHistory onOpenConversation={noop} onOpenSettings={noop} />, 'en')
    expect(await screen.findByText(/Settings › Modules and plugins › Web search/)).toBeVisible()
    expect(screen.queryByText('No web searches yet.')).toBeNull()
    expect(screen.queryByRole('list')).toBeNull()
  })

  it('shows an entry whose data is not a list of results without an expand control', async () => {
    backend.History.mockResolvedValue({
      enabled: true,
      entries: [
        { conversationId: 'c1', conversationTitle: 'Trip', callId: 'call-1', query: 'hotels', data: { oops: 1 } },
      ],
    })
    renderInLocale(<WebSearchHistory onOpenConversation={noop} onOpenSettings={noop} />, 'en')
    expect(await screen.findByText('hotels')).toBeVisible()
    expect(screen.queryByRole('button', { expanded: false })).toBeNull()
    expect(screen.getByRole('button', { name: 'Trip' })).toBeVisible()
  })

  it('speaks French', async () => {
    backend.History.mockResolvedValue({ enabled: false, entries: [] })
    renderInLocale(<WebSearchHistory onOpenConversation={noop} onOpenSettings={noop} />, 'fr')
    expect(await screen.findByText(/Réglages › Modules et plugins › Recherche web/)).toBeVisible()
    expect(screen.getByRole('button', { name: 'Ouvrir les réglages' })).toBeVisible()
  })
})
