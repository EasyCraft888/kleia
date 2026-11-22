import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./validation.feature')

function approval(over: Partial<PendingApproval> = {}): PendingApproval {
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-11-21T09:20:00Z',
    tool: 'email.send',
    args: { to: 'Julien Morel', subject: 'Agenda', body: 'Hello' },
    chain: ['agent:agent', 'plugin:docker'],
    reason: 'policy',
    scopes: ['once', 'session'],
    ...over,
  }
}

const emailToJulien = approval()

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  // Answers recorded outside mock state (cleared between steps).
  const answers: { id: string; answer: Answer }[] = []
  BeforeEachScenario(() => {
    answers.length = 0
  })
  const show = (queue: PendingApproval[]) => {
    render(
      <TooltipProvider>
        <ValidationDialog
          queue={queue}
          onAnswer={(id, answer) => {
            answers.push({ id, answer })
          }}
        />
      </TooltipProvider>,
    )
  }
  const pendingEmail = () => {
    show([emailToJulien])
  }
  const titled = (_ctx: unknown, title: string) => {
    expect(screen.getByRole('dialog')).toHaveAccessibleName(title)
  }

  Scenario('an action set to Ask is described in plain language', ({ Given, Then, And }) => {
    Given(
      'a pending validation of "email.send" to "Julien Morel", called by the plugin "docker", set to Ask',
      pendingEmail,
    )
    Then('the dialog is titled {string}', titled)
    And('the call chain reads {string}, {string} then {string}', (_ctx, a: string, b: string, c: string) => {
      for (const text of [a, b, c]) {
        expect(screen.getAllByText(text)[0]).toBeVisible()
      }
    })
    And('the reason says {string} is set to Ask', (_ctx, tool: string) => {
      expect(screen.getByRole('dialog')).toHaveAccessibleDescription(new RegExp(`${tool} is set to Ask`))
    })
  })

  Scenario('approve for this session', ({ Given, When, Then }) => {
    Given(
      'a pending validation of "email.send" to "Julien Morel", called by the plugin "docker", set to Ask',
      pendingEmail,
    )
    When('I choose {string} and click {string}', async (_ctx, scope: string, button: string) => {
      await userEvent.click(screen.getByRole('radio', { name: scope }))
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the validation is answered {string} for the scope {string}', (_ctx, verdict: string, scope: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict, scope } }])
    })
  })

  Scenario('refuse with a note for the model', ({ Given, When, Then }) => {
    Given(
      'a pending validation of "email.send" to "Julien Morel", called by the plugin "docker", set to Ask',
      pendingEmail,
    )
    When('I write the note {string} and click {string}', async (_ctx, note: string, button: string) => {
      await userEvent.type(screen.getByRole('textbox', { name: /Note for the model/ }), note)
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the validation is answered {string} with the note {string}', (_ctx, verdict: string, note: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict, note } }])
    })
  })

  Scenario('Esc refuses', ({ Given, When, Then }) => {
    Given(
      'a pending validation of "email.send" to "Julien Morel", called by the plugin "docker", set to Ask',
      pendingEmail,
    )
    When('I press Esc', async () => {
      await userEvent.keyboard('{Escape}')
    })
    Then('the validation is answered {string}', (_ctx, verdict: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict } }])
    })
  })

  Scenario('in a tainted conversation, "For this session" is unavailable', ({ Given, Then, And }) => {
    Given('a pending validation of {string} in a tainted conversation', (_ctx, tool: string) => {
      show([
        approval({ tool, args: { path: '/tmp/a' }, reason: 'contaminated', scopes: ['once'], chain: ['agent:agent'] }),
      ])
    })
    Then('the reason says the conversation contains external content', () => {
      expect(screen.getByRole('dialog')).toHaveAccessibleDescription(/contains external content/)
    })
    And('{string} is disabled', (_ctx, name: string) => {
      expect(screen.getByRole('radio', { name })).toBeDisabled()
    })
  })

  Scenario('uncheck files to keep them', ({ Given, Then, When }) => {
    Given(
      'a pending deletion of {string} weighing {int} bytes and {string} weighing {int} bytes',
      (_ctx, a: string, sizeA: number, b: string, sizeB: number) => {
        show([
          approval({
            tool: 'files.delete',
            args: {
              files: [
                { path: a, size: sizeA },
                { path: b, size: sizeB },
              ],
            },
            chain: ['agent:agent'],
          }),
        ])
      },
    )
    Then('the dialog is titled {string}', titled)
    When('I uncheck {string}', async (_ctx, path: string) => {
      await userEvent.click(screen.getByRole('checkbox', { name: path }))
    })
    Then('the summary reads {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
    When('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then(
      'the validation is answered {string} with only {string} left to delete',
      (_ctx, verdict: string, path: string) => {
        expect(answers).toEqual([
          { id: 'a1', answer: { verdict, scope: 'once', editedArgs: { files: [{ path, size: 1000000 }] } } },
        ])
      },
    )
  })

  Scenario('two pending validations are counted', ({ Given, Then }) => {
    Given('two pending validations', () => {
      show([emailToJulien, approval({ id: 'a2', tool: 'files.write' })])
    })
    Then('the dialog shows {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
  })

  Scenario('the dialog is translated', ({ Given, Then, And }) => {
    Given('a pending validation of "email.send" to "Julien Morel", shown in "fr"', () => {
      renderInLocale(
        <TooltipProvider>
          <ValidationDialog queue={[emailToJulien]} onAnswer={() => undefined} />
        </TooltipProvider>,
        'fr',
      )
    })
    Then('the dialog is titled {string}', titled)
    And('the buttons read {string} and {string}', (_ctx, a: string, b: string) => {
      expect(screen.getByRole('button', { name: a })).toBeVisible()
      expect(screen.getByRole('button', { name: b })).toBeVisible()
    })
  })

  Scenario('a tool without a dedicated view has its arguments in a generated form', ({ Given, When, Then }) => {
    Given(
      'a pending validation of {string} whose schema has a {string} text field, with the title {string}',
      (_ctx, tool: string, field: string, title: string) => {
        show([
          approval({
            tool,
            args: { [field]: title },
            chain: ['agent:agent'],
            schema: { type: 'object', required: [field], properties: { [field]: { type: 'string', title: 'Title' } } },
          }),
        ])
      },
    )
    When(
      'I change the field {string} to {string} and click {string}',
      async (_ctx, _field: string, value: string, button: string) => {
        const input = screen.getByLabelText('Title')
        await userEvent.clear(input)
        await userEvent.type(input, value)
        await userEvent.click(screen.getByRole('button', { name: button }))
      },
    )
    Then(
      'the validation is answered {string} with the edited title {string}',
      (_ctx, verdict: string, title: string) => {
        expect(answers).toEqual([{ id: 'a1', answer: { verdict, scope: 'once', editedArgs: { title } } }])
      },
    )
  })

  Scenario('a deletion asked by the files module lists its paths', ({ Given, Then, And }) => {
    Given('a pending deletion of the paths {string} and {string}', (_ctx, a: string, b: string) => {
      show([approval({ tool: 'files.delete', view: 'files', args: { paths: [a, b] }, chain: ['agent:agent'] })])
    })
    Then('the dialog is titled {string}', titled)
    And('{string} and {string} are listed, checked, to be deleted', (_ctx, a: string, b: string) => {
      for (const path of [a, b]) {
        expect(screen.getByRole('checkbox', { name: path })).toBeChecked()
      }
      expect(screen.getByRole('button', { name: 'Delete 2 files' })).toBeEnabled()
    })
  })

  Scenario('creating a file is described in plain language', ({ Given, Then }) => {
    Given('a pending creation of the file {string}', (_ctx, path: string) => {
      show([approval({ tool: 'files.create', args: { path, content: 'Monday' }, chain: ['agent:agent'] })])
    })
    Then('the dialog is titled {string}', titled)
  })

  Scenario('moving a file is described in plain language', ({ Given, Then }) => {
    Given('a pending move of {string} to {string}', (_ctx, from: string, to: string) => {
      show([approval({ tool: 'files.move', args: { from, to }, chain: ['agent:agent'] })])
    })
    Then('the dialog is titled {string}', titled)
  })

  Scenario('the confirmation of a deletion lists every file concerned', ({ Given, Then, And }) => {
    const paths: string[] = []
    Given('a pending deletion of {int} files named {string}', (_ctx, count: number, pattern: string) => {
      paths.length = 0
      for (let n = 1; n <= count; n++) {
        paths.push(pattern.replace('{n}', String(n)))
      }
      show([approval({ tool: 'files.delete', view: 'files', args: { paths }, chain: ['agent:agent'] })])
    })
    Then('the dialog is titled {string}', titled)
    And('each of the {int} files is listed, checked, to be deleted', (_ctx, count: number) => {
      const list = screen.getByRole('group', { name: 'Files' })
      expect(within(list).getAllByRole('checkbox')).toHaveLength(count)
      for (const path of paths) {
        expect(within(list).getByRole('checkbox', { name: path })).toBeChecked()
        expect(within(list).getByText(path)).toBeInTheDocument()
      }
    })
  })
})
