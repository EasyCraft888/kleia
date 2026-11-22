import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { WebSearchResults } from './WebSearchResults'

const browser = vi.hoisted(() => ({ openExternal: vi.fn<(url: string) => Promise<void>>() }))
vi.mock('../api/openExternal', () => browser)

const result = { title: 'Go', url: 'https://example.org/go', snippet: 'A guide.' }

describe('WebSearchResults', () => {
  it('shows the full URL as the tooltip of the title and clamps the snippet', () => {
    render(<WebSearchResults results={[result]} query="go" />)
    expect(screen.getByRole('link', { name: 'Go' })).toHaveAttribute('title', 'https://example.org/go')
    expect(screen.getByText('A guide.')).toHaveClass('line-clamp-3')
  })

  it('opens the link in the system browser', () => {
    browser.openExternal.mockResolvedValue(undefined)
    render(<WebSearchResults results={[result]} query="go" />)
    expect(fireEvent.click(screen.getByRole('link', { name: 'Go' }))).toBe(false)
    expect(browser.openExternal).toHaveBeenCalledExactlyOnceWith('https://example.org/go')
  })

  it('says there are no results in French', () => {
    renderInLocale(<WebSearchResults results={[]} query="zzqx" />, 'fr')
    expect(screen.getByText('Aucun résultat pour « zzqx »')).toBeVisible()
  })

  it('names the list of results', () => {
    renderInLocale(<WebSearchResults results={[result]} query="go" />, 'fr')
    expect(screen.getByRole('list', { name: 'Résultats de la recherche web' })).toBeVisible()
  })
})
