import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import { expect } from 'vitest'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./scripted-page-approval.feature')

/**
 * A scripted page from a contaminated conversation, as the core sends it:
 * Kleia's reasons as codes, the script found in the details, "once" only
 * (ADR 0088).
 */
function escalated(name: string, script: string): PendingApproval {
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-12-03T09:20:00Z',
    tool: 'artifact.create',
    args: { name, content: '<button onclick="start()">Play</button>' },
    chain: ['agent:agent'],
    reason: 'contaminated',
    contaminated: true,
    scopes: ['once'],
    escalations: ['artifact.page_has_script', 'artifact.conversation_contaminated'],
    details: { script },
  }
}

describeFeature(feature, ({ Scenario }) => {
  const pending = (_ctx: unknown, name: string, script: string) => {
    render(
      <TooltipProvider>
        <ValidationDialog queue={[escalated(name, script)]} onAnswer={() => undefined} />
      </TooltipProvider>,
    )
  }
  const given =
    'a pending validation of the page {string}, escalated because it has script and the conversation is contaminated, with the script {string}'

  Scenario('Kleia says why it asks and names the script it found', ({ Given, Then, And }) => {
    Given(given, pending)
    const says = (_ctx: unknown, statement: string) => {
      expect(within(screen.getByRole('dialog')).getByText(statement)).toBeVisible()
    }
    Then('the dialog says {string}', says)
    And('the dialog says {string}', says)
    And('the dialog names the script found {string}', (_ctx, script: string) => {
      expect(screen.getByRole('dialog')).toHaveTextContent(script)
    })
  })

  Scenario('only "yes, this time" is offered, besides refusing', ({ Given, Then, And }) => {
    Given(given, pending)
    Then('the only choice reads {string}', (_ctx, choice: string) => {
      const group = screen.getByLabelText('Scope')
      expect(Array.from(group.querySelectorAll('[role="radio"]')).map((radio) => radio.textContent)).toEqual([choice])
    })
    And('neither {string} nor {string} is offered', (_ctx, session: string, always: string) => {
      expect(screen.queryByRole('radio', { name: session })).toBeNull()
      expect(screen.queryByRole('radio', { name: always })).toBeNull()
    })
    And('the user can refuse', () => {
      expect(screen.getByRole('button', { name: 'Refuse' })).toBeEnabled()
    })
  })
})
