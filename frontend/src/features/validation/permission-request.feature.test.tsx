import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./permission-request.feature')

/** A permissions.request as the backend sends it (internal/command/permissions.go). */
function request(
  tool: string,
  level: string,
  folders: string[],
  reason: string,
  aboveCeiling = false,
): PendingApproval {
  return {
    id: 'p1',
    conversation: 'c1',
    requestedAt: '2026-11-27T09:20:00Z',
    tool: 'permissions.request',
    view: 'permission',
    args: { tool, level, reason },
    chain: ['agent:agent'],
    reason: 'policy',
    scopes: aboveCeiling ? ['once'] : ['once', 'conversation'],
    permission: {
      tool,
      level,
      reason,
      ...(folders.length > 0 ? { constraints: { folders } } : {}),
      ...(aboveCeiling ? { aboveCeiling } : {}),
    },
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
  const pending = (_ctx: unknown, tool: string, level: string, folder: string, reason: string) => {
    render(dialog([request(tool, level, [folder], reason)]))
  }
  const given = 'a pending request for {string} at {string} inside {string} because {string}'
  const titled = (_ctx: unknown, title: string) => {
    expect(screen.getByRole('dialog')).toHaveAccessibleName(title)
  }
  const reads = (_ctx: unknown, a: string, b: string, c: string) => {
    const section = screen.getByRole('region', { name: /Permission/ })
    for (const text of [a, b, c]) {
      expect(section).toHaveTextContent(text)
    }
  }
  const answered = (_ctx: unknown, verdict: string, scope: string) => {
    expect(answers).toEqual([{ id: 'p1', answer: { verdict, scope } }])
  }

  Scenario("the request shows the tool, the level, the bounds and the model's reason", ({ Given, Then, And }) => {
    Given(given, pending)
    Then('the dialog is titled {string}', titled)
    And('the request reads {string}, {string} and {string}', reads)
    And("the reason {string} is marked as the assistant's words", (_ctx, reason: string) => {
      const quote = screen.getByText(reason).closest('figure')
      expect(quote).not.toBeNull()
      expect(quote).toHaveTextContent(/The assistant’s words, not Kleia’s/)
    })
  })

  Scenario('grant for this conversation', ({ Given, When, Then }) => {
    Given(given, pending)
    When('I choose {string} and click {string}', async (_ctx, scope: string, button: string) => {
      await userEvent.click(screen.getByRole('radio', { name: scope }))
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the request is answered {string} for the scope {string}', answered)
  })

  Scenario('grant once', ({ Given, When, Then }) => {
    Given(given, pending)
    When('I click {string}', async (_ctx, button: string) => {
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the request is answered {string} for the scope {string}', answered)
  })

  Scenario('refusing returns a refusal with a note', ({ Given, When, Then }) => {
    Given(given, pending)
    When('I write the note {string} and click {string}', async (_ctx, note: string, button: string) => {
      await userEvent.type(screen.getByRole('textbox', { name: /Note for the model/ }), note)
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the request is answered {string} with the note {string}', (_ctx, verdict: string, note: string) => {
      expect(answers).toEqual([{ id: 'p1', answer: { verdict, note } }])
    })
  })

  Scenario("a request above the user's rules cannot be granted for the conversation", ({ Given, Then, When }) => {
    Given("a pending request for {string} at {string} above the user's rules", (_ctx, tool: string, level: string) => {
      render(dialog([request(tool, level, [], 'many notes to take', true)]))
    })
    Then('{string} is disabled', (_ctx, name: string) => {
      expect(screen.getByRole('radio', { name })).toBeDisabled()
    })
    When('I focus {string}', async (_ctx, name: string) => {
      const item = screen.getByRole('radio', { name })
      await userEvent.hover(item.parentElement ?? item)
      ;(item.parentElement ?? item).focus()
    })
    Then("the dialog explains that the user's own rules are stricter for this tool", async () => {
      expect((await screen.findAllByText(/your own rules are stricter for this tool/))[0]).toBeInTheDocument()
    })
  })

  Scenario('the request is translated', ({ Given, Then, And }) => {
    Given(
      'a pending request for {string} at {string} without bounds, shown in "fr"',
      (_ctx, tool: string, level: string) => {
        renderInLocale(dialog([request(tool, level, [], 'pour le rapport')]), 'fr')
      },
    )
    Then('the dialog is titled {string}', titled)
    And('the request reads {string}, {string} and {string}', reads)
  })
})
