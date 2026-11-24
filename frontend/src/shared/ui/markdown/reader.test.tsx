import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { plainText } from './copy'
import { Markdown } from './Markdown'

const ANSWER = 'Intro.\n\n```py\nprint(1)\n```\n\nOutro.'

describe('Markdown in the DOM', () => {
  it('keeps its blocks when an answer stops streaming: a code block keeps its state', async () => {
    const user = userEvent.setup()
    const { rerender } = render(
      <Markdown onOpenLink={() => undefined} streaming>
        {ANSWER}
      </Markdown>,
    )
    const wrap = screen.getByRole('button', { name: 'Wrap lines' })
    await user.click(wrap)
    rerender(<Markdown onOpenLink={() => undefined}>{ANSWER}</Markdown>)
    // The same button, still pressed: the block was not remounted.
    expect(screen.getByRole('button', { name: 'Wrap lines' })).toBe(wrap)
    expect(wrap).toHaveAttribute('aria-pressed', 'true')
  })

  it('copies as text what is read, without the code block controls', () => {
    const { container } = render(<Markdown onOpenLink={() => undefined}>{ANSWER}</Markdown>)
    const text = plainText(container.querySelector<HTMLElement>('.md') ?? container)
    expect(text).toContain('print(1)')
    expect(text).not.toMatch(/Copy code|py\n/)
    expect(container.querySelector('.md')).not.toHaveAttribute('data-md-copying')
  })

  it('follows a footnote inside the document, never through the link opener', async () => {
    const user = userEvent.setup()
    const onOpenLink = vi.fn()
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
    render(<Markdown onOpenLink={onOpenLink}>{'A claim.[^1]\n\n[^1]: The source.'}</Markdown>)
    scroll.mockClear()
    await user.click(screen.getByRole('link', { name: '1' }))
    expect(onOpenLink).not.toHaveBeenCalled()
    expect(scroll).toHaveBeenCalledTimes(1)
    expect(scroll.mock.contexts[0]).toHaveProperty('id', 'user-content-fn-1')
  })

  it('jumps to a heading of the document from a #link', async () => {
    const user = userEvent.setup()
    const onOpenLink = vi.fn()
    const scroll = vi.spyOn(Element.prototype, 'scrollIntoView')
    render(
      <Markdown onOpenLink={onOpenLink} headingIds>
        {'See [setup](#setup).\n\n## Setup\n\nSteps.'}
      </Markdown>,
    )
    scroll.mockClear()
    await user.click(screen.getByRole('link', { name: 'setup' }))
    expect(onOpenLink).not.toHaveBeenCalled()
    expect(scroll.mock.contexts[0]).toHaveProperty('id', 'setup')
  })

  it('still hands other links to the opener', async () => {
    const user = userEvent.setup()
    const onOpenLink = vi.fn()
    render(<Markdown onOpenLink={onOpenLink}>{'[site](https://example.org)'}</Markdown>)
    await user.click(screen.getByRole('link', { name: 'site' }))
    expect(onOpenLink).toHaveBeenCalledWith('https://example.org')
  })
})
