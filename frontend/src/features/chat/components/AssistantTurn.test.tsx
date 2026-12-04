import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { Turn } from '../model/thread'
import { AssistantTurn } from './AssistantTurn'

const answer = (extra: Partial<Turn> = {}): Turn => ({
  role: 'assistant',
  text: 'Three days in Lisbon.',
  toolCalls: [],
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
