import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./contaminated-approval.feature')

/** A call in a contaminated conversation, as the core sends it (ADR 0079). */
function tainted(
  tool: string,
  reason: string,
  scopes: string[] = ['once', 'conversation', 'defaults'],
): PendingApproval {
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-11-27T09:20:00Z',
    tool,
    args: { path: '/tmp/a' },
    chain: ['agent:agent'],
    reason,
    contaminated: true,
    scopes,
  }
}

/** A permissions.request in a contaminated conversation. */
function taintedRequest(tool: string, level: string): PendingApproval {
  return {
    ...tainted('permissions.request', 'policy'),
    id: 'p1',
    view: 'permission',
    args: { tool, level, reason: 'the report' },
    permission: { tool, level, reason: 'the report' },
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
  const pendingWrite = (_ctx: unknown, tool: string) => {
    render(dialog([tainted(tool, 'contaminated')]))
  }
  const warns = () => {
    expect(screen.getByRole('status')).toHaveTextContent(/contains external content/)
  }
  const choose = async (_ctx: unknown, name: string) => {
    await userEvent.click(screen.getByRole('radio', { name }))
  }
  const chooseAndClick = async (_ctx: unknown, name: string, button: string) => {
    await userEvent.click(screen.getByRole('radio', { name }))
    await userEvent.click(screen.getByRole('button', { name: button }))
  }
  const click = async (_ctx: unknown, button: string) => {
    await userEvent.click(screen.getByRole('button', { name: button }))
  }
  const choicesRead = (_ctx: unknown, a: string, b: string) => {
    const group = screen.getByLabelText(/^(Scope|Portée)$/)
    const radios = Array.from(group.querySelectorAll('[role="radio"]')).map((r) => r.textContent)
    expect(radios).toEqual([a, b])
  }
  const answeredAlways = (_ctx: unknown, verdict: string, scope: string) => {
    expect(answers).toEqual([{ id: answers[0]?.id, answer: { verdict, scope, evenContaminated: true } }])
  }
  const taintReason = () => {
    expect(screen.getByRole('dialog')).toHaveAccessibleDescription(/contains external content/)
  }

  Scenario('a tool call to confirm warns and offers "this time" and "always"', ({ Given, Then, And }) => {
    Given('a pending validation of {string} in a contaminated conversation', pendingWrite)
    Then('a warning says the conversation contains external content', warns)
    And('the choices read {string} and {string}', choicesRead)
    And('"For this session" is not offered', () => {
      expect(screen.queryByRole('radio', { name: 'For this session' })).toBeNull()
    })
  })

  Scenario('approving this time', ({ Given, When, Then }) => {
    Given('a pending validation of {string} in a contaminated conversation', pendingWrite)
    When('I click {string}', click)
    Then('the validation is answered {string} for the scope {string}', (_ctx, verdict: string, scope: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict, scope } }])
    })
  })

  Scenario('always, for this conversation', ({ Given, When, Then, And }) => {
    Given('a pending validation of {string} in a contaminated conversation', pendingWrite)
    When('I choose {string}', choose)
    Then('the dialog asks where to save it: {string} or {string}', (_ctx, a: string, b: string) => {
      const where = screen.getByLabelText('Where to save it')
      expect(where).toHaveTextContent(a)
      expect(where).toHaveTextContent(b)
    })
    And('the warning says the tool will run without asking, even in contaminated conversations', () => {
      expect(screen.getByRole('status')).toHaveTextContent(
        /without asking from now on, even in contaminated conversations/,
      )
    })
    When('I click {string}', click)
    Then('the validation is answered {string}, even in contaminated conversations, for {string}', answeredAlways)
  })

  Scenario("always, for the user's defaults", ({ Given, When, And, Then }) => {
    Given('a pending validation of {string} in a contaminated conversation', pendingWrite)
    When('I choose {string}', choose)
    And('I choose {string} and click {string}', chooseAndClick)
    Then('the validation is answered {string}, even in contaminated conversations, for {string}', answeredAlways)
  })

  Scenario('the strict rule hides "always"', ({ Given, Then, And }) => {
    Given(
      'a pending validation of {string} in a contaminated conversation offered "once" only',
      (_ctx, tool: string) => {
        render(dialog([tainted(tool, 'contaminated', ['once'])]))
      },
    )
    Then('a warning says the conversation contains external content', warns)
    And('the only choice reads {string}', (_ctx, a: string) => {
      const group = screen.getByLabelText('Scope')
      expect(Array.from(group.querySelectorAll('[role="radio"]')).map((r) => r.textContent)).toEqual([a])
    })
  })

  Scenario('a tool set to Ask shows both the taint and its own reason', ({ Given, Then, And }) => {
    Given('a pending validation of {string}, set to Ask, in a contaminated conversation', (_ctx, tool: string) => {
      render(dialog([tainted(tool, 'policy')]))
    })
    Then('the reason says the conversation contains external content', taintReason)
    And('the reason says {string} is set to Ask', (_ctx, tool: string) => {
      expect(screen.getByRole('dialog')).toHaveAccessibleDescription(new RegExp(`${tool} is set to Ask`))
    })
  })

  Scenario('a call outside its constraints shows both the taint and the constraints', ({ Given, Then, And }) => {
    Given(
      'a pending validation of {string}, outside its constraints, in a contaminated conversation',
      (_ctx, tool: string) => {
        render(dialog([tainted(tool, 'constraint')]))
      },
    )
    Then('the reason says the conversation contains external content', taintReason)
    And('the reason says the call is outside the constraints of {string}', (_ctx, tool: string) => {
      expect(screen.getByRole('dialog')).toHaveAccessibleDescription(
        new RegExp(`outside the folders, accounts or recipients .*${tool}`),
      )
    })
  })

  Scenario(
    'a permission request in a contaminated conversation offers "this time" and "always"',
    ({ Given, Then, When, And }) => {
      Given(
        'a pending request for {string} at {string} in a contaminated conversation',
        (_ctx, tool: string, level: string) => {
          render(dialog([taintedRequest(tool, level)]))
        },
      )
      Then('a warning says the conversation contains external content', warns)
      When('I choose {string}', choose)
      And('I choose {string} and click {string}', chooseAndClick)
      Then('the validation is answered {string}, even in contaminated conversations, for {string}', answeredAlways)
    },
  )

  Scenario(
    'a permission asked at "Ask before each call" keeps its usual choices, behind the warning',
    ({ Given, Then, And }) => {
      Given(
        'a pending request for {string} at {string} in a contaminated conversation',
        (_ctx, tool: string, level: string) => {
          render(dialog([{ ...taintedRequest(tool, level), scopes: ['once', 'conversation'] }]))
        },
      )
      Then('a warning says the conversation contains external content', warns)
      And('the choices read {string} and {string}', choicesRead)
    },
  )

  Scenario('an action outside its constraints offers "yes, this time" only, and says why', ({ Given, Then, And }) => {
    Given(
      'a pending validation of {string}, outside its constraints, in a contaminated conversation offered "once" only',
      (_ctx, tool: string) => {
        render(dialog([tainted(tool, 'constraint', ['once'])]))
      },
    )
    Then('the only choice reads {string}', (_ctx, a: string) => {
      const group = screen.getByLabelText('Scope')
      expect(Array.from(group.querySelectorAll('[role="radio"]')).map((r) => r.textContent)).toEqual([a])
    })
    And('the dialog says "always" would widen the constraints', () => {
      expect(screen.getByText(/“always” would widen them/)).toBeVisible()
    })
  })

  Scenario('the dialog is translated', ({ Given, Then }) => {
    Given('a pending validation of {string} in a contaminated conversation, shown in "fr"', (_ctx, tool: string) => {
      renderInLocale(dialog([tainted(tool, 'contaminated')]), 'fr')
    })
    Then('the choices read {string} and {string}', choicesRead)
  })
})
