import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ToolCallBlock } from './components/ToolCallBlock'
import type { ToolCall } from './model/thread'

const feature = await loadFeature('./tool-blocks.feature')

const shows = (...texts: string[]) => {
  for (const text of texts) {
    expect(screen.getByText(text)).toBeVisible()
  }
}
const expand = async () => {
  await userEvent.click(screen.getByRole('button', { name: /^Details of/ }))
}

describeFeature(feature, ({ Scenario }) => {
  Scenario('a running tool cannot be expanded yet', ({ Given, Then, And }) => {
    Given('the tool {string} is running on {string}', (_ctx, name: string, subject: string) => {
      render(
        <ToolCallBlock
          call={{
            id: '1',
            name,
            args: { subject },
            status: 'running',
            startedAt: Date.now(),
            known: true,
            object: subject,
          }}
        />,
      )
    })
    Then('the block shows {string}, {string} and {string}', (_ctx, a: string, b: string, c: string) => {
      shows(a, b, c)
    })
    And('the block cannot be expanded', () => {
      expect(screen.queryByRole('button')).toBeNull()
    })
  })

  Scenario('a finished tool expands to its arguments and result', ({ Given, Then, When }) => {
    Given(
      'the tool {string} succeeded in {int} ms with the result {string}',
      (_ctx, name: string, ms: number, result: string) => {
        render(
          <ToolCallBlock
            call={{ id: '1', name, args: { project: 'committee' }, status: 'success', durationMs: ms, result }}
          />,
        )
      },
    )
    Then('the block shows {string} and {string}', (_ctx, a: string, b: string) => {
      shows(a, b)
    })
    When('I expand the block', expand)
    Then('the arguments and the result {string} are shown', (_ctx, result: string) => {
      expect(screen.getByText(/"project": "committee"/)).toBeVisible()
      shows(result)
    })
  })

  Scenario('a refused tool', ({ Given, Then }) => {
    Given('the tool {string} was refused', (_ctx, name: string) => {
      render(<ToolCallBlock call={{ id: '1', name, args: {}, status: 'refused', outcome: 'rejected' }} />)
    })
    Then('the block shows {string}', (_ctx, text: string) => {
      shows(text)
    })
  })

  Scenario('a failed tool shows its error from its code', ({ Given, When, Then, And }) => {
    Given('the tool {string} failed with the code {string}', (_ctx, name: string, code: string) => {
      const call: ToolCall = {
        id: '1',
        name,
        args: {},
        status: 'error',
        outcome: 'failed',
        error: { code, params: {} },
      }
      render(<ToolCallBlock call={call} />)
    })
    When('I expand the block', expand)
    Then('the block shows {string}', (_ctx, text: string) => {
      shows(text)
    })
    And('the error {string} is shown', (_ctx, text: string) => {
      expect(screen.getByRole('alert')).toHaveTextContent(text)
    })
  })

  Scenario('a tool called by a sub-agent awaiting validation', ({ Given, Then }) => {
    Given('the sub-agent {string} calls {string}, awaiting validation', (_ctx, subagent: string, name: string) => {
      render(
        <ToolCallBlock
          call={{
            id: '1',
            name,
            args: {},
            status: 'awaiting',
            chain: ['agent:agent', `subagent:${subagent}`],
            known: true,
          }}
        />,
      )
    })
    Then('the block shows {string} and {string}', (_ctx, a: string, b: string) => {
      shows(a, b)
    })
  })

  Scenario('the block is translated', ({ Given, Then }) => {
    Given('the tool {string} succeeded in {int} ms, shown in {string}', (_ctx, name: string, ms: number) => {
      renderInLocale(<ToolCallBlock call={{ id: '1', name, args: {}, status: 'success', durationMs: ms }} />, 'fr')
    })
    Then('the block shows {string} and {string}', (_ctx, a: string, b: string) => {
      shows(a, b)
    })
  })

  Scenario('a memory refused during an incognito conversation says why', ({ Given, When, Then }) => {
    Given('the tool {string} failed with the code {string}', (_ctx, name: string, code: string) => {
      const call: ToolCall = {
        id: '1',
        name,
        args: {},
        status: 'error',
        outcome: 'failed',
        error: { code, params: {} },
      }
      render(<ToolCallBlock call={call} />)
    })
    When('I expand the block', expand)
    Then('the error {string} is shown', (_ctx, text: string) => {
      expect(screen.getByRole('alert')).toHaveTextContent(text)
    })
  })
})
