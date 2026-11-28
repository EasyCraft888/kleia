import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { ToolCall } from '@/features/chat'
import { renderToolResult } from './toolResults'

const search = (data: unknown): ToolCall => ({
  id: '1',
  name: 'websearch.search',
  args: { query: 'go' },
  status: 'success',
  result: '1. Go',
  data,
})

describe('renderToolResult', () => {
  it('shows the cards of a web search with valid data', () => {
    const view = renderToolResult(
      search({ results: [{ title: 'Go', url: 'https://example.org', snippet: 'A guide.' }] }),
    )
    render(<>{view}</>)
    expect(screen.getByRole('link', { name: 'Go' })).toBeVisible()
  })

  it('shows the empty state with the query of the call', () => {
    render(<>{renderToolResult(search({ results: [] }))}</>)
    expect(screen.getByText('No results for “go”')).toBeVisible()
  })

  it.each([
    ['missing data (an older conversation)', undefined],
    ['invalid data', { results: 'nope' }],
  ])('falls back to the text on %s', (_name, data) => {
    expect(renderToolResult(search(data))).toBeNull()
  })

  it('has no view for other tools', () => {
    expect(renderToolResult({ ...search({ results: [] }), name: 'files.read' })).toBeNull()
  })
})
