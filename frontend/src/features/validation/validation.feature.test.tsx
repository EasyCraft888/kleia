import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect } from 'vitest'
import { createI18n } from '@/shared/i18n'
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
    chain: ['agent:agent'],
    reason: 'policy',
    scopes: ['once', 'session'],
    ...over,
  }
}

const emailToJulien = approval()

/** A side-effect tool escalated by the taint: "this time" or "always" (ADR 0079). */
function taintedWrite(tool: string): PendingApproval {
  return approval({
    tool,
    args: { path: '/tmp/a' },
    reason: 'contaminated',
    contaminated: true,
    scopes: ['once', 'conversation', 'defaults'],
    chain: ['agent:agent'],
  })
}

/** email.send's input schema, as the backend sends it (internal/modules/email/send.go). */
const emailSendSchema = {
  type: 'object',
  required: ['to', 'subject', 'body'],
  properties: {
    account: { type: 'string', pattern: '^[a-z0-9_]{1,32}$' },
    to: { type: 'array', items: { type: 'string', format: 'email' } },
    cc: { type: 'array', items: { type: 'string', format: 'email' } },
    bcc: { type: 'array', items: { type: 'string', format: 'email' } },
    subject: { type: 'string', pattern: '^[^\\r\\n]*$' },
    body: { type: 'string' },
  },
  additionalProperties: false,
}

/** A draft of email.send from the account "work", in its dedicated view. */
function emailDraft(from: string, to: string, subject: string, body: string): PendingApproval {
  return approval({
    tool: 'email.send',
    view: 'email',
    args: { account: 'work', to: [to], subject, body },
    chain: ['agent:agent'],
    scopes: ['once'],
    schema: emailSendSchema,
    details: { from },
  })
}

const fridayDraft = emailDraft('alice.martin@work.test', 'bob@example.test', 'Lunch', 'See you on Friday.')

/** email.send's input schema with the reply arguments (E10-10): the threading is the assistant's. */
const emailReplySchema = {
  ...emailSendSchema,
  properties: {
    ...emailSendSchema.properties,
    inReplyTo: { type: 'string', minLength: 1 },
    thread: {
      type: 'object',
      properties: {
        inReplyTo: { type: 'string' },
        references: { type: 'array', items: { type: 'string' }, maxItems: 20 },
      },
      additionalProperties: false,
    },
  },
}

/**
 * A reply of email.send as Prepare hands it to the window (E10-10): the
 * original's ref and threading in the arguments, its sender, subject and
 * date in the details.
 */
function emailReply(replyFrom: string, replySubject: string, replyDate: string): PendingApproval {
  return approval({
    tool: 'email.send',
    view: 'email',
    args: {
      account: 'work',
      to: ['bob@example.test'],
      subject: 'Re: Lunch on Friday',
      body: 'Friday it is.',
      inReplyTo: 'work.s1:v1.7.42.INBOX',
      thread: { inReplyTo: '<lunch-3@example.test>', references: ['<lunch-1@example.test>', '<lunch-3@example.test>'] },
    },
    chain: ['agent:agent'],
    scopes: ['once'],
    schema: emailReplySchema,
    details: { from: 'alice.martin@work.test', replyFrom, replySubject, replyDate },
  })
}

/** A sentence of the source locale, by key: the steps never hard-code it. */
function sourceText(key: string): string {
  const i18n = createI18n('en')
  expect(i18n.exists(key), `the locale key ${key}`).toBe(true)
  return (i18n.t as unknown as (k: string) => string)(key)
}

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
    Given('a pending validation of "email.send" to "Julien Morel", set to Ask', pendingEmail)
    Then('the dialog is titled {string}', titled)
    And('the call chain reads {string} then {string}', (_ctx, a: string, b: string) => {
      for (const text of [a, b]) {
        expect(screen.getAllByText(text)[0]).toBeVisible()
      }
    })
    And('the reason says {string} is set to Ask', (_ctx, tool: string) => {
      expect(screen.getByRole('dialog')).toHaveAccessibleDescription(new RegExp(`${tool} is set to Ask`))
    })
  })

  /** A note the sub-agent "name" wants to create (E37-1): the chain carries its link. */
  const subagentNote = (name: string) =>
    approval({ tool: 'notes.create', args: { title: 'Summary' }, chain: ['agent:agent', `subagent:${name}`] })
  const chainReads = (_ctx: unknown, a: string, b: string, c: string) => {
    for (const text of [a, b, c]) {
      expect(screen.getAllByText(text)[0]).toBeVisible()
    }
  }

  Scenario('an action asked by a sub-agent names it in the call chain', ({ Given, Then }) => {
    Given('a pending validation of "notes.create" asked by the sub-agent {string}', (_ctx, name: string) => {
      show([subagentNote(name)])
    })
    Then('the call chain reads {string}, {string} then {string}', chainReads)
  })

  Scenario('the sub-agent in the call chain is translated', ({ Given, Then }) => {
    Given(
      'a pending validation of "notes.create" asked by the sub-agent {string}, shown in "fr"',
      (_ctx, name: string) => {
        renderInLocale(
          <TooltipProvider>
            <ValidationDialog queue={[subagentNote(name)]} onAnswer={() => undefined} />
          </TooltipProvider>,
          'fr',
        )
      },
    )
    Then('the call chain reads {string}, {string} then {string}', chainReads)
  })

  Scenario('approve for this session', ({ Given, When, Then }) => {
    Given('a pending validation of "email.send" to "Julien Morel", set to Ask', pendingEmail)
    When('I choose {string} and click {string}', async (_ctx, scope: string, button: string) => {
      await userEvent.click(screen.getByRole('radio', { name: scope }))
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the validation is answered {string} for the scope {string}', (_ctx, verdict: string, scope: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict, scope } }])
    })
  })

  Scenario('refuse with a note for the model', ({ Given, When, Then }) => {
    Given('a pending validation of "email.send" to "Julien Morel", set to Ask', pendingEmail)
    When('I write the note {string} and click {string}', async (_ctx, note: string, button: string) => {
      await userEvent.type(screen.getByRole('textbox', { name: /Note for the model/ }), note)
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the validation is answered {string} with the note {string}', (_ctx, verdict: string, note: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict, note } }])
    })
  })

  Scenario('Esc refuses', ({ Given, When, Then }) => {
    Given('a pending validation of "email.send" to "Julien Morel", set to Ask', pendingEmail)
    When('I press Esc', async () => {
      await userEvent.keyboard('{Escape}')
    })
    Then('the validation is answered {string}', (_ctx, verdict: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict } }])
    })
  })

  Scenario('in a tainted conversation, approving once needs no second click', ({ Given, When, Then }) => {
    Given('a pending validation of {string} in a tainted conversation', (_ctx, tool: string) => {
      show([taintedWrite(tool)])
    })
    When('I click {string}', async (_ctx, button: string) => {
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the validation is answered {string} for the scope {string}', (_ctx, verdict: string, scope: string) => {
      expect(answers).toEqual([{ id: 'a1', answer: { verdict, scope } }])
    })
  })

  Scenario('a tool set to Ask in a tainted conversation is flagged as tainted', ({ Given, Then }) => {
    Given('a pending validation of {string}, set to Ask, in a tainted conversation', (_ctx, tool: string) => {
      show([approval({ tool, args: { title: 'x' }, reason: 'policy', contaminated: true, chain: ['agent:agent'] })])
    })
    Then('the reason says the conversation contains external content', () => {
      expect(screen.getByRole('dialog')).toHaveAccessibleDescription(/contains external content/)
    })
  })

  Scenario('an action offered "once" only cannot be approved for the session', ({ Given, Then }) => {
    Given('a pending validation of {string} offered "once" only', (_ctx, tool: string) => {
      show([approval({ tool, scopes: ['once'] })])
    })
    Then('{string} is disabled', (_ctx, name: string) => {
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

  const pendingDraft = (_ctx: unknown, from: string, to: string, subject: string, body: string) => {
    show([emailDraft(from, to, subject, body)])
  }
  const draftField = (name: string) => screen.getByRole('textbox', { name })
  const changeField = async (_ctx: unknown, name: string, value: string) => {
    const input = draftField(name)
    await userEvent.clear(input)
    await userEvent.type(input, value)
  }
  const buttonDisabled = (_ctx: unknown, name: string) => {
    expect(screen.getByRole('button', { name })).toBeDisabled()
  }
  const readOnlySender = (_ctx: unknown, label: string, address: string) => {
    expect(screen.getByText(label)).toBeVisible()
    expect(screen.getByText(address)).toBeVisible()
    const editable = screen.queryAllByDisplayValue(address).filter((el) => !el.hasAttribute('readonly'))
    expect(editable).toEqual([])
  }
  const editableFields = (_ctx: unknown, ...names: string[]) => {
    for (const name of names) {
      const field = draftField(name)
      expect(field).toBeEnabled()
      expect(field).not.toHaveAttribute('readonly')
    }
  }

  Scenario(
    'the recipients, subject and body of an email draft are edited before approving',
    ({ Given, When, Then }) => {
      Given(
        'a pending email draft from {string} to {string}, with the subject {string} and the body {string}',
        pendingDraft,
      )
      When(
        'I edit the draft as follows and click {string}:',
        async (_ctx, button: string, rows: { field: string; value: string }[]) => {
          for (const { field, value } of rows) {
            await changeField(_ctx, field, value)
          }
          await userEvent.click(screen.getByRole('button', { name: button }))
        },
      )
      Then('the validation is answered {string} with the edited email:', (_ctx, verdict: string, edited: string) => {
        expect(answers).toEqual([
          {
            id: 'a1',
            answer: {
              verdict,
              scope: 'once',
              editedArgs: JSON.parse(edited) as unknown,
            },
          },
        ])
      })
    },
  )

  Scenario('an invalid address is pointed out and blocks the approval', ({ Given, When, Then, And }) => {
    Given(
      'a pending email draft from {string} to {string}, with the subject {string} and the body {string}',
      pendingDraft,
    )
    When('I change the field {string} of the draft to {string}', changeField)
    Then('the field {string} is marked invalid with the message {string}', (_ctx, name: string, message: string) => {
      expect(draftField(name)).toBeInvalid()
      expect(screen.getByText(message)).toBeVisible()
    })
    And('{string} is disabled', buttonDisabled)
  })

  Scenario('a draft without any recipient cannot be approved', ({ Given, When, Then, And }) => {
    Given(
      'a pending email draft from {string} to {string}, with the subject {string} and the body {string}',
      pendingDraft,
    )
    When('I clear the field {string} of the draft', async (_ctx, name: string) => {
      await userEvent.clear(draftField(name))
    })
    Then('the draft says it has no recipient', () => {
      expect(screen.getByText(sourceText('validation.noRecipient'))).toBeVisible()
    })
    And('{string} is disabled', buttonDisabled)
  })

  Scenario('the sender address is shown and cannot be edited', ({ Given, Then, And }) => {
    Given(
      'a pending email draft from {string} to {string}, with the subject {string} and the body {string}',
      pendingDraft,
    )
    Then('the draft shows {string} {string}, read-only', readOnlySender)
    And('the fields {string}, {string}, {string}, {string} and {string} can be edited', editableFields)
  })

  Scenario('the email draft is translated', ({ Given, Then, And }) => {
    Given('a pending email draft from "alice.martin@work.test" to "bob@example.test", shown in "fr"', () => {
      renderInLocale(
        <TooltipProvider>
          <ValidationDialog queue={[fridayDraft]} onAnswer={() => undefined} />
        </TooltipProvider>,
        'fr',
      )
    })
    Then('the draft shows {string} {string}, read-only', readOnlySender)
    And('the fields {string}, {string}, {string}, {string} and {string} can be edited', editableFields)
  })

  const pendingReply = (_ctx: unknown, from: string, subject: string, date: string) => {
    show([emailReply(from, subject, date)])
  }
  /** The line is one element's text, whatever spans it holds, and no field the user can type in. */
  const readOnlyLine = (_ctx: unknown, line: string) => {
    const lines = screen.queryAllByText((_content, el) => {
      const text = el?.textContent ?? ''
      return text === line && [...(el?.children ?? [])].every((child) => child.textContent !== line)
    })
    expect(lines, `elements reading "${line}"`).toHaveLength(1)
    expect(lines[0]).toBeVisible()
    expect(lines[0]?.closest('input, textarea, [contenteditable="true"]')).toBeNull()
    expect(screen.queryAllByDisplayValue(line)).toEqual([])
  }

  Scenario('a reply draft shows, read-only, the message it answers', ({ Given, Then }) => {
    Given('a pending email reply to {string} about {string}, received {any}', pendingReply)
    Then('the draft shows the read-only line {string}', readOnlyLine)
  })

  Scenario("the original's sender and subject are shown as plain text", ({ Given, Then, And }) => {
    Given('a pending email reply to {string} about {string}, received {any}', pendingReply)
    Then('the draft shows the read-only line {string}', readOnlyLine)
    And('the draft shows no link', () => {
      expect(screen.queryAllByRole('link')).toEqual([])
    })
  })

  Scenario('the reply line is translated', ({ Given, Then }) => {
    Given(
      'a pending email reply to {string} about {string}, received {any}, shown in "fr"',
      (_ctx, from: string, subject: string, date: string) => {
        renderInLocale(
          <TooltipProvider>
            <ValidationDialog queue={[emailReply(from, subject, date)]} onAnswer={() => undefined} />
          </TooltipProvider>,
          'fr',
        )
      },
    )
    Then('the draft shows the read-only line {string}', readOnlyLine)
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

  const pendingScript = (script: string, over: Partial<PendingApproval> = {}) => {
    show([
      approval({
        tool: 'demo.run',
        view: 'command',
        args: { script },
        chain: ['agent:agent'],
        scopes: ['once'],
        details: { command: script },
        ...over,
      }),
    ])
  }
  const summaryRegion = () => screen.getByRole('region', { name: sourceText('validation.command.summary') })

  Scenario("a model's summary of the script is shown above it, with a warning", ({ Given, Then, And }) => {
    Given('a pending script {string} summarized as {string}', (_ctx, script: string, summary: string) => {
      pendingScript(script, { summary })
    })
    Then('the summary reads {string}', (_ctx, summary: string) => {
      expect(within(summaryRegion()).getByText(summary)).toBeInTheDocument()
    })
    And('the summary warns that a model wrote it and that the script below is what runs', () => {
      expect(within(summaryRegion()).getByText(sourceText('validation.command.summaryDisclaimer'))).toBeInTheDocument()
    })
    And('the command line reads {string}', (_ctx, command: string) => {
      const section = screen.getByRole('region', { name: sourceText('validation.command.title') })
      expect(within(section).getByText(command)).toBeInTheDocument()
    })
  })

  Scenario('while the summary is being written, the dialog says so and can be answered', ({ Given, Then, And }) => {
    Given('a pending script {string} whose summary is being written', (_ctx, script: string) => {
      pendingScript(script, { explaining: true })
    })
    Then('the summary says it is being written', () => {
      expect(within(summaryRegion()).getByRole('status')).toHaveTextContent(
        sourceText('validation.command.summaryLoading'),
      )
    })
    And('{string} is enabled', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeEnabled()
    })
  })

  Scenario('without a summary, the script is shown alone', ({ Given, Then }) => {
    Given('a pending script {string} with no summary', (_ctx, script: string) => {
      pendingScript(script)
    })
    Then('no summary is shown', () => {
      expect(screen.queryByRole('region', { name: sourceText('validation.command.summary') })).toBeNull()
    })
  })

  /** bash.run's confirmation as its preparation hands it to the window (F16-6). */
  const bashScript = (script: string, folder: string, sandbox: string, network: string): PendingApproval =>
    approval({
      tool: 'bash.run',
      view: 'command',
      args: { script },
      chain: ['agent:agent'],
      scopes: ['once'],
      details: { command: script, folder, sandbox, network },
    })
  /** The value beside a row of the command view, found by its visible label. */
  const rowValue = (label: string) => screen.getByText(label, { selector: 'dt' }).nextElementSibling

  Scenario('a script is shown whole, with its folder, its sandbox and its network', ({ Given, Then, And }) => {
    Given(
      'a pending script {string} in {string} sandboxed by {string} with the network {string}',
      (_ctx, script: string, folder: string, sandbox: string, network: string) => {
        show([bashScript(script, folder, sandbox, network)])
      },
    )
    Then('the command line reads {string}', (_ctx, command: string) => {
      const section = screen.getByRole('region', { name: sourceText('validation.command.title') })
      expect(within(section).getByText(command)).toBeInTheDocument()
    })
    And('the folder reads {string}', (_ctx, folder: string) => {
      expect(rowValue(sourceText('validation.command.folder'))).toHaveTextContent(folder)
    })
    And('the sandbox reads {string}', (_ctx, sandbox: string) => {
      expect(rowValue(sourceText('validation.command.sandbox'))).toHaveTextContent(sandbox)
    })
    And('the network reads {string}', (_ctx, network: string) => {
      expect(rowValue(sourceText('validation.command.network'))).toHaveTextContent(network)
    })
  })

  Scenario("a script with no sandbox says it runs with all the user's rights", ({ Given, Then, And }) => {
    Given(
      'a pending script {string} in {string} sandboxed by {string} with the network {string}',
      (_ctx, script: string, folder: string, sandbox: string, network: string) => {
        show([bashScript(script, folder, sandbox, network)])
      },
    )
    Then('the sandbox reads {string}', (_ctx, sandbox: string) => {
      expect(rowValue(sourceText('validation.command.sandbox'))).toHaveTextContent(sandbox)
    })
    And('the network reads {string}', (_ctx, network: string) => {
      expect(rowValue(sourceText('validation.command.network'))).toHaveTextContent(network)
    })
  })

  Scenario('the sandbox and the network of a script are translated', ({ Given, Then, And }) => {
    Given(
      'a pending script {string} in {string} sandboxed by {string} with the network {string}, shown in "fr"',
      (_ctx, script: string, folder: string, sandbox: string, network: string) => {
        renderInLocale(
          <TooltipProvider>
            <ValidationDialog queue={[bashScript(script, folder, sandbox, network)]} onAnswer={() => undefined} />
          </TooltipProvider>,
          'fr',
        )
      },
    )
    Then('the row {string} reads {string}', (_ctx, label: string, value: string) => {
      expect(rowValue(label)).toHaveTextContent(value)
    })
    And('the row {string} reads {string}', (_ctx, label: string, value: string) => {
      expect(rowValue(label)).toHaveTextContent(value)
    })
  })

  /** The command line as the window shows it. */
  const commandLine = () =>
    within(screen.getByRole('region', { name: sourceText('validation.command.title') })).getByText(
      (_content, element) => element?.tagName === 'PRE',
    )

  Scenario('a character of a script that would not show is written as its code point', ({ Given, Then, And }) => {
    Given(
      'a pending script {string} whose <RLO> is a right-to-left override and <LRI> a left-to-right isolate',
      (_ctx, script: string) => {
        const trojan = script.replace('<RLO>', '‮').replace('<LRI>', '⁦')
        show([bashScript(trojan, '/Users/me/work', 'sandbox-exec', 'off')])
      },
    )
    Then('the command line reads {string}', (_ctx, command: string) => {
      expect(commandLine().textContent).toBe(command)
    })
    And('{string} and {string} are marked in the command line', (_ctx, first: string, second: string) => {
      const marked = Array.from(commandLine().querySelectorAll('mark'), (mark) => mark.textContent)
      expect(marked).toEqual([first, second])
    })
    And('the command line holds no bidi control', () => {
      expect(commandLine().textContent).not.toMatch(/[‪-‮⁦-⁩]/u)
    })
  })

  /** gh api's confirmation as the gh profile prepares it (F16-3). */
  const apiCall = (tool: string, command: string, method: string, path: string): PendingApproval =>
    approval({
      tool,
      view: 'command',
      args: { args: command.split(' ').slice(1) },
      chain: ['agent:agent'],
      scopes: ['once', 'session'],
      details: { command, folder: '/Users/me/work', effect: 'write', method, path },
    })

  Scenario('a GitHub API call shows its method and its path', ({ Given, Then, And }) => {
    Given(
      'a pending {string} call {string} with the method {string} and the path {string}',
      (_ctx, tool: string, command: string, method: string, path: string) => {
        show([apiCall(tool, command, method, path)])
      },
    )
    Then('the row {string} reads {string}', (_ctx, label: string, value: string) => {
      expect(rowValue(label)).toHaveTextContent(value)
    })
    And('the row {string} reads {string}', (_ctx, label: string, value: string) => {
      expect(rowValue(label)).toHaveTextContent(value)
    })
  })

  Scenario('the method and the path of an API call are translated', ({ Given, Then, And }) => {
    Given(
      'a pending {string} call {string} with the method {string} and the path {string}, shown in "fr"',
      (_ctx, tool: string, command: string, method: string, path: string) => {
        renderInLocale(
          <TooltipProvider>
            <ValidationDialog queue={[apiCall(tool, command, method, path)]} onAnswer={() => undefined} />
          </TooltipProvider>,
          'fr',
        )
      },
    )
    Then('the row {string} reads {string}', (_ctx, label: string, value: string) => {
      expect(rowValue(label)).toHaveTextContent(value)
    })
    And('the row {string} reads {string}', (_ctx, label: string, value: string) => {
      expect(rowValue(label)).toHaveTextContent(value)
    })
  })

  Scenario('an action outside the constraints of its rule says so', ({ Given, Then, And }) => {
    Given('a pending validation of {string} outside the constraints of its rule', (_ctx, tool: string) => {
      show([approval({ tool, args: { path: '/tmp/a.txt' }, reason: 'constraint', chain: ['agent:agent'] })])
    })
    Then('the reason says the action is outside what the permissions set for {string}', (_ctx, tool: string) => {
      const reason = sourceText('validation.reason.constraint')
        .replace(/<[^>]+>/g, '')
        .replace('{{tool}}', tool)
      expect(screen.getByRole('dialog')).toHaveAccessibleDescription(new RegExp(reason))
    })
    And('{string} can be chosen', (_ctx, name: string) => {
      expect(screen.getByRole('radio', { name })).toBeEnabled()
    })
  })
})
