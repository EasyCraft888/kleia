import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { expect } from 'vitest'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./project-permission.feature')

/** A permissions.request of a project conversation, as the backend sends it (internal/command/permissions.go). */
function request(
  tool: string,
  level: string,
  scopes: string,
  options: { aboveCeiling?: boolean; contaminated?: boolean } = {},
): PendingApproval {
  return {
    id: 'p1',
    conversation: 'c1',
    requestedAt: '2026-11-27T09:20:00Z',
    tool: 'permissions.request',
    view: 'permission',
    args: { tool, level, reason: 'the report' },
    chain: ['agent:agent'],
    reason: 'policy',
    scopes: scopes.split(', '),
    ...(options.contaminated === true ? { contaminated: true } : {}),
    permission: { tool, level, reason: 'the report', ...(options.aboveCeiling === true ? { aboveCeiling: true } : {}) },
  }
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  const answers: { id: string; answer: Answer }[] = []
  BeforeEachScenario(() => {
    answers.length = 0
  })
  const dialog = (queue: PendingApproval[]): ReactElement => (
    <TooltipProvider>
      <ValidationDialog
        queue={queue}
        onAnswer={(id, answer) => {
          answers.push({ id, answer })
        }}
      />
    </TooltipProvider>
  )
  const inProject = 'a pending request for {string} at {string} in a project conversation, offered {string}'
  const pending = (_ctx: unknown, tool: string, level: string, scopes: string) => {
    render(dialog([request(tool, level, scopes)]))
  }

  Scenario("a request within the project's rules may be granted for this project", ({ Given, When, Then, And }) => {
    Given(inProject, pending)
    When('I choose {string} and click {string}', async (_ctx, scope: string, button: string) => {
      await userEvent.click(screen.getByRole('radio', { name: scope }))
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the request is answered {string} for the scope {string}', (_ctx, verdict: string, scope: string) => {
      expect(answers).toEqual([{ id: 'p1', answer: { verdict, scope } }])
    })
    And('the dialog said {string} applies to every conversation of the project', () => {
      expect(screen.getAllByText(/every conversation of this project/).length).toBeGreaterThan(0)
    })
  })

  Scenario('above the project\'s rules, only "this project" saves it', ({ Given, Then, And }) => {
    Given(
      "a pending request for {string} at {string} above the project's rules, offered {string}",
      (_ctx, tool: string, level: string, scopes: string) => {
        render(dialog([request(tool, level, scopes, { aboveCeiling: true })]))
      },
    )
    Then('{string} cannot be chosen', (_ctx, name: string) => {
      expect(screen.getByRole('radio', { name })).toBeDisabled()
    })
    And('{string} can be chosen', (_ctx, name: string) => {
      expect(screen.getByRole('radio', { name })).toBeEnabled()
    })
  })

  Scenario('outside a project there is no "this project"', ({ Given, Then }) => {
    Given('a pending request for {string} at {string} in a conversation of no project, offered {string}', pending)
    Then('there is no {string} choice', (_ctx, name: string) => {
      expect(screen.queryByRole('radio', { name })).toBeNull()
    })
  })

  Scenario(
    'in a contaminated project conversation, "always" may be saved in the project',
    ({ Given, When, And, Then }) => {
      Given(
        'a pending request for {string} at {string} in a contaminated project conversation',
        (_ctx, tool: string, level: string) => {
          render(dialog([request(tool, level, 'once, conversation, project, defaults', { contaminated: true })]))
        },
      )
      When('I choose {string}', async (_ctx, name: string) => {
        await userEvent.click(screen.getByRole('radio', { name }))
      })
      And('I choose {string} and click {string}', async (_ctx, name: string, button: string) => {
        await userEvent.click(screen.getByRole('radio', { name }))
        await userEvent.click(screen.getByRole('button', { name: button }))
      })
      Then(
        'the request is answered {string}, even in contaminated conversations, for {string}',
        (_ctx, verdict: string, scope: string) => {
          expect(answers).toEqual([{ id: 'p1', answer: { verdict, scope, evenContaminated: true } }])
        },
      )
    },
  )
})
