import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { findRanges } from './find/useFind'
import { MarkdownDocument } from './MarkdownDocument'

const DOC = '# Garden\n\nPlant the tulips.\n\n## Spring\n\nTulips in March, then more tulips.\n\n## Summer\n\nWater.'

describe('MarkdownDocument', () => {
  it('lists its headings in a table of contents that scrolls to them', async () => {
    const user = userEvent.setup()
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
    render(<MarkdownDocument onOpenLink={() => undefined}>{DOC}</MarkdownDocument>)
    const toc = await screen.findByRole('navigation', { name: 'On this page' })
    expect(
      within(toc)
        .getAllByRole('link')
        .map((l) => l.textContent),
    ).toEqual(['Garden', 'Spring', 'Summer'])
    await user.click(within(toc).getByRole('link', { name: 'Summer' }))
    expect(scroll).toHaveBeenCalled()
  })

  it('has no table of contents for a short document', async () => {
    render(<MarkdownDocument onOpenLink={() => undefined}>{'# One\n\ntext'}</MarkdownDocument>)
    await new Promise((r) => requestAnimationFrame(r))
    expect(screen.queryByRole('navigation')).toBeNull()
  })

  it('finds every match, steps through them, and closes with Escape', async () => {
    const user = userEvent.setup()
    render(<MarkdownDocument onOpenLink={() => undefined}>{DOC}</MarkdownDocument>)
    await user.click(screen.getByRole('button', { name: 'Find in document' }))
    const field = screen.getByRole('searchbox', { name: 'Find in document' })
    expect(field).toHaveFocus()
    await user.type(field, 'tulips')
    await waitFor(() => {
      expect(screen.getByText('1 of 3')).toBeVisible()
    })
    await user.keyboard('{Enter}')
    expect(screen.getByText('2 of 3')).toBeVisible()
    fireEvent.keyDown(field, { key: 'Enter', shiftKey: true })
    expect(screen.getByText('1 of 3')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Previous match' }))
    expect(screen.getByText('3 of 3')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Next match' }))
    expect(screen.getByText('1 of 3')).toBeVisible()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('searchbox')).toBeNull()
  })

  it('says when nothing matches', async () => {
    const user = userEvent.setup()
    render(<MarkdownDocument onOpenLink={() => undefined}>{DOC}</MarkdownDocument>)
    await user.click(screen.getByRole('button', { name: 'Find in document' }))
    await user.type(screen.getByRole('searchbox'), 'roses')
    await waitFor(() => {
      expect(screen.getByText('No results')).toBeVisible()
    })
    expect(screen.getByRole('button', { name: 'Next match' })).toBeDisabled()
  })

  it('opens the find bar with Cmd+F', async () => {
    const user = userEvent.setup()
    render(<MarkdownDocument onOpenLink={() => undefined}>{DOC}</MarkdownDocument>)
    await user.click(screen.getByRole('button', { name: 'Find in document' }))
    await user.click(screen.getByRole('button', { name: 'Close search' }))
    screen.getByRole('button', { name: 'Find in document' }).focus()
    await user.keyboard('{Meta>}f{/Meta}')
    expect(screen.getByRole('searchbox')).toBeVisible()
  })

  it('opens the find bar with Cmd+F after a click in the text, and again after Escape', async () => {
    const user = userEvent.setup()
    render(<MarkdownDocument onOpenLink={() => undefined}>{DOC}</MarkdownDocument>)
    await user.click(screen.getByText('Plant the tulips.'))
    await user.keyboard('{Meta>}f{/Meta}')
    expect(screen.getByRole('searchbox')).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('searchbox')).toBeNull()
    await user.keyboard('{Control>}f{/Control}')
    expect(screen.getByRole('searchbox')).toBeVisible()
  })

  it('does not scroll back to the match when the content changes', async () => {
    const user = userEvent.setup()
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
    const { rerender } = render(<MarkdownDocument onOpenLink={() => undefined}>{DOC}</MarkdownDocument>)
    await user.click(screen.getByRole('button', { name: 'Find in document' }))
    // One input, so no scan of a prefix ("w", "wa"…) lands after the
    // clear below: the scroll of the query itself is awaited first.
    await user.click(screen.getByRole('searchbox'))
    await user.paste('water')
    await waitFor(() => {
      expect(screen.getByText('1 of 1')).toBeVisible()
      expect(scroll).toHaveBeenCalled()
    })
    scroll.mockClear()
    rerender(<MarkdownDocument onOpenLink={() => undefined}>{`${DOC}\n\nMore text.`}</MarkdownDocument>)
    await screen.findByText('More text.')
    await new Promise((r) => requestAnimationFrame(r))
    expect(scroll).not.toHaveBeenCalled()
    expect(screen.getByText('1 of 1')).toBeVisible()
  })
})

describe('findRanges', () => {
  it('ignores case and accents', () => {
    const root = document.createElement('div')
    root.innerHTML = '<p>Café, CAFE and cafe</p><p>no</p>'
    expect(findRanges(root, 'cafe').map((r) => r.toString())).toEqual(['Café', 'CAFE', 'cafe'])
    expect(findRanges(root, '')).toEqual([])
  })

  it('finds text written decomposed (NFD), as macOS file names are', () => {
    const root = document.createElement('div')
    root.innerHTML = `<p>${'Café'.normalize('NFD')} and été</p>`
    expect(findRanges(root, 'cafe').map((r) => r.toString())).toEqual(['Café'.normalize('NFD')])
    expect(findRanges(root, 'ete').map((r) => r.toString())).toEqual(['été'])
  })

  it("skips the reader's own controls", () => {
    const root = document.createElement('div')
    root.innerHTML = '<div data-md-chrome=""><span>Copy code</span></div><p>copy that</p>'
    expect(findRanges(root, 'copy').map((r) => r.startContainer.parentElement?.tagName)).toEqual(['P'])
  })
})
