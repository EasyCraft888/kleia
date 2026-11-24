import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { CodeBlock } from './CodeBlock'
import { highlight, resolveLanguage } from './highlight'

function lines(count: number): string {
  return Array.from({ length: count }, (_, i) => `line ${String(i + 1)}`).join('\n')
}

describe('CodeBlock', () => {
  it('shows its language and copies its code', async () => {
    const user = userEvent.setup()
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    render(<CodeBlock code={'print("hi")\n'} language="python" />)
    expect(screen.getByText('python')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Copy code' }))
    expect(writeText).toHaveBeenCalledWith('print("hi")')
    expect(await screen.findByRole('button', { name: 'Copied' })).toBeVisible()
  })

  it('reads "Code" without a language', () => {
    render(<CodeBlock code="plain" />)
    expect(screen.getByText('Code')).toBeVisible()
  })

  it('highlights a known language once complete', async () => {
    const { container } = render(<CodeBlock code="const a = 1" language="ts" />)
    await waitFor(() => {
      expect(container.querySelector('pre')).toHaveAttribute('data-highlighted')
    })
    expect(container.querySelector('span[style]')).not.toBeNull()
  })

  it('stays plain text while its fence streams', async () => {
    const { container } = render(<CodeBlock code="const a = 1" language="ts" complete={false} />)
    await new Promise((r) => setTimeout(r, 50))
    expect(container.querySelector('pre')).not.toHaveAttribute('data-highlighted')
  })

  it('toggles line wrapping', async () => {
    const user = userEvent.setup()
    const { container } = render(<CodeBlock code="x" />)
    const wrap = screen.getByRole('button', { name: 'Wrap lines' })
    await user.click(wrap)
    expect(wrap).toHaveAttribute('aria-pressed', 'true')
    expect(container.querySelector('pre')).toHaveClass('md-code-wrap')
  })

  it('collapses a long block and shows it all on request', async () => {
    const user = userEvent.setup()
    const { container } = render(<CodeBlock code={lines(40)} />)
    expect(container.querySelector('pre')).toHaveClass('md-code-collapsed', 'md-code-numbered')
    await user.click(screen.getByRole('button', { name: 'Show all 40 lines' }))
    expect(container.querySelector('pre')).not.toHaveClass('md-code-collapsed')
    expect(screen.getByRole('button', { name: 'Collapse' })).toBeVisible()
  })

  it('never collapses a block still streaming', () => {
    render(<CodeBlock code={lines(40)} complete={false} />)
    expect(screen.queryByRole('button', { name: /Show all/ })).toBeNull()
  })

  it('marks the added and removed lines of a diff', () => {
    const { container } = render(<CodeBlock code={'--- a\n+++ b\n@@ -1 +1 @@\n-old\n+new\n same'} language="diff" />)
    const kinds = Array.from(container.querySelectorAll('.md-code-line')).map((l) => l.getAttribute('data-diff'))
    expect(kinds).toEqual(['meta', 'meta', 'hunk', 'del', 'add', null])
    expect(within(container).getByText('+new')).toBeVisible()
  })
})

describe('highlight', () => {
  it('knows aliases and refuses unknown languages', async () => {
    expect(await resolveLanguage('golang')).toBe('go')
    expect(await resolveLanguage('TS')).toBe('ts')
    expect(await resolveLanguage('klingon')).toBeUndefined()
    expect(await resolveLanguage('text')).toBeUndefined()
    expect(await highlight('x', 'klingon')).toBeUndefined()
  })

  it('gives every token its colour in both themes, and caches', async () => {
    const tokens = await highlight('let x = 1', 'js')
    const first = tokens?.[0]?.[0]
    expect(first?.content).toBe('let')
    expect(first?.light).toMatch(/^#/)
    expect(first?.dark).toMatch(/^#/)
    expect(await highlight('let x = 1', 'js')).toBe(tokens)
  })

  it('leaves very large blocks plain', async () => {
    expect(await highlight('x'.repeat(70_000), 'js')).toBeUndefined()
  })
})
