import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect } from 'vitest'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./changed-page-approval.feature')

/** The model's arguments: the page by its record's id, and its new content. */
const ARGS = { artifact: 'f3a9c2e1', content: '<h1>Budget 2027</h1>' }

/**
 * A change of a page, escalated as the core sends it: Kleia's reasons as
 * codes, the file in the details, "once" only (ADR 0088).
 */
function change(name: string, escalations: string[], details: Record<string, string>): PendingApproval {
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-12-03T09:20:00Z',
    tool: 'artifact.update',
    args: ARGS,
    chain: ['agent:agent'],
    reason: 'policy',
    contaminated: escalations.includes('artifact.conversation_contaminated'),
    scopes: ['once'],
    escalations,
    details: { file: name, ...details },
  }
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  const answers: { id: string; answer: Answer }[] = []
  BeforeEachScenario(() => {
    answers.length = 0
  })
  const show = (approval: PendingApproval) => {
    render(
      <TooltipProvider>
        <ValidationDialog
          queue={[approval]}
          onAnswer={(id, answer) => {
            answers.push({ id, answer })
          }}
        />
      </TooltipProvider>,
    )
  }
  const editedOutside = 'a pending change of the page {string}, escalated because its file was edited outside Kleia'
  const pendingEdited = (_ctx: unknown, name: string) => {
    show(change(name, ['artifact.edited_outside'], {}))
  }

  Scenario('Kleia says the file was changed outside Kleia and names it', ({ Given, Then, And }) => {
    Given(editedOutside, pendingEdited)
    Then('the dialog says {string}', (_ctx, statement: string) => {
      expect(within(screen.getByRole('dialog')).getByText(statement)).toBeVisible()
    })
    And('the dialog names the file {string}', (_ctx, name: string) => {
      expect(screen.getByRole('dialog')).toHaveTextContent(name)
    })
  })

  Scenario('the user has the change written as a new page beside it', ({ Given, When, Then }) => {
    Given(editedOutside, pendingEdited)
    When('the user clicks {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the change is approved this time, with the model\'s arguments and "beside" set', () => {
      expect(answers).toEqual([
        { id: 'a1', answer: { verdict: 'approved', scope: 'once', editedArgs: { ...ARGS, beside: true } } },
      ])
    })
  })
})
