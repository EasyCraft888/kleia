import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { ToolCall, Turn } from '../model/thread'
import { AssistantTurn } from './AssistantTurn'

const answer = (extra: Partial<Turn> = {}): Turn => ({
  role: 'assistant',
  text: 'Three days in Lisbon.',
  toolCalls: [],
  parts: [{ kind: 'text', text: 'Three days in Lisbon.' }],
  index: 3,
  forkable: true,
  ...extra,
})

const show = (turn: Turn, streaming = false) => {
  const onFork = vi.fn()
  renderInLocale(
    <AssistantTurn
      turn={turn}
      currency="EUR"
      streaming={streaming}
      renderToolCall={() => null}
      renderAnswer={() => undefined}
      showDetails
      onFork={onFork}
    />,
    'en',
  )
  return onFork
}

describe('the fork of an answer (ADR 0091)', () => {
  it('forks from the stored position of a saved final answer', async () => {
    const onFork = show(answer())
    await userEvent.click(screen.getByRole('button', { name: 'Fork from here' }))
    expect(onFork).toHaveBeenCalledWith(3)
  })

  it('is not offered on an answer being written', () => {
    show(answer(), true)
    expect(screen.queryByRole('button', { name: 'Fork from here' })).toBeNull()
  })

  it('is not offered on an answer not saved yet', () => {
    const live = answer()
    delete live.index
    show(live)
    expect(screen.queryByRole('button', { name: 'Fork from here' })).toBeNull()
  })

  it('is not offered where the backend does not offer it', () => {
    show(answer({ forkable: false }))
    expect(screen.queryByRole('button', { name: 'Fork from here' })).toBeNull()
  })
})

describe('the texts and the calls of an answer (F1-8)', () => {
  const call: ToolCall = { id: 'call-1', name: 'email.send', args: {}, status: 'success', known: true, object: 'Q3' }
  const interleaved = answer({
    text: 'Let me **send** it.\n\nDone.',
    toolCalls: [call],
    parts: [
      { kind: 'text', text: 'Let me **send** it.' },
      { kind: 'tool', id: 'call-1' },
      { kind: 'text', text: 'Done.' },
    ],
  })
  const render = (showDetails: boolean) =>
    renderInLocale(
      <AssistantTurn
        turn={interleaved}
        currency="EUR"
        streaming={false}
        renderToolCall={(shown) => <span>block {shown.id}</span>}
        renderAnswer={() => undefined}
        showDetails={showDetails}
      />,
      'en',
    )

  it('shows them in the order they happened', () => {
    render(true)
    const before = screen.getByText('send').closest('p')
    const block = screen.getByText('block call-1')
    const after = screen.getByText('Done.')
    expect(before?.compareDocumentPosition(block)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
    expect(block.compareDocumentPosition(after)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
  })

  it('hides the calls without the details', () => {
    render(false)
    expect(screen.queryByText('block call-1')).toBeNull()
    expect(screen.getByText('Done.')).toBeVisible()
  })

  it('copies as text every text of the answer, never its calls', async () => {
    const user = userEvent.setup()
    render(true)
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    await user.click(screen.getByRole('button', { name: 'Copy as text' }))
    expect(writeText).toHaveBeenLastCalledWith('Let me send it.\n\nDone.')
  })

  it('copies as Markdown the whole answer', async () => {
    const user = userEvent.setup()
    render(true)
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    await user.click(screen.getByRole('button', { name: 'Copy as Markdown' }))
    expect(writeText).toHaveBeenLastCalledWith('Let me **send** it.\n\nDone.')
  })

  const streamed = (parts: Turn['parts'], status: ToolCall['status'] = 'success') =>
    renderInLocale(
      <AssistantTurn
        turn={answer({ text: 'Let me send it.', toolCalls: [{ ...call, status }], parts })}
        currency="EUR"
        streaming
        renderToolCall={(shown) => <span>block {shown.id}</span>}
        renderAnswer={() => undefined}
        showDetails
      />,
      'en',
    )

  it('while it writes after a call, shows the cursor after the text being written', () => {
    streamed([
      { kind: 'text', text: 'Let me send it.' },
      { kind: 'tool', id: 'call-1' },
      { kind: 'text', text: 'Done' },
    ])
    const cursor = screen.getByRole('status', { name: 'The assistant is writing' })
    expect(screen.getByText('Done').compareDocumentPosition(cursor)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
    expect(screen.getByText('block call-1').compareDocumentPosition(cursor)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
  })

  it('after a finished call, shows no cursor above it but the working indicator at the end', () => {
    streamed([
      { kind: 'text', text: 'Let me send it.' },
      { kind: 'tool', id: 'call-1' },
    ])
    expect(screen.queryByRole('status', { name: 'The assistant is writing' })).toBeNull()
    const working = screen.getByRole('status', { name: 'The assistant is working' })
    expect(screen.getByText('block call-1').compareDocumentPosition(working)).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
  })
})
