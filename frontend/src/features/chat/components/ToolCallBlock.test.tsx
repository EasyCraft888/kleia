import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { ToolCall } from '../model/thread'
import { ToolCallBlock } from './ToolCallBlock'

const delegate = (extra: Partial<ToolCall>): ToolCall => ({
  id: 'd',
  name: 'core.delegate',
  args: { name: 'research', task: 't', tools: [] },
  status: 'running',
  ...extra,
})

describe('the sub-agent row of a delegate block', () => {
  it('is absent while the delegate call awaits its own confirmation, or has not returned', () => {
    renderInLocale(
      <>
        <ToolCallBlock
          call={delegate({ status: 'awaiting', approval: { id: 'a', prior: 'running' } })}
          onCancelSubAgent={() => undefined}
        />
        <ToolCallBlock call={delegate({})} onCancelSubAgent={() => undefined} />
      </>,
      'en',
    )
    expect(screen.queryByRole('button', { name: /^Cancel sub-agent/ })).toBeNull()
    expect(screen.queryByText('Thinking')).toBeNull()
  })

  it('shows once the sub-agent started, and while it awaits a confirmation', () => {
    const data = { name: 'research', state: 'running', model: 'openai/gpt' }
    renderInLocale(
      <ToolCallBlock call={delegate({ status: 'awaiting', data })} onCancelSubAgent={() => undefined} />,
      'en',
    )
    expect(screen.getByRole('button', { name: 'Cancel sub-agent research' })).toBeVisible()
    expect(screen.getByText('Awaiting your confirmation')).toBeVisible()
  })
})
