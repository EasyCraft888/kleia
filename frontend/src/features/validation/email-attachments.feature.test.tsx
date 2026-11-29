import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect } from 'vitest'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./email-attachments.feature')

/** email.send's input schema with its attachments, as the backend sends it (internal/modules/email/send.go). */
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
    attachments: { type: 'array', items: { type: 'string', minLength: 1 }, maxItems: 10 },
    attachmentFiles: {
      type: 'array',
      maxItems: 10,
      items: {
        type: 'object',
        required: ['path', 'size', 'sha256'],
        properties: {
          path: { type: 'string' },
          size: { type: 'integer', minimum: 0 },
          sha256: { type: 'string', pattern: '^[0-9a-f]{64}$' },
        },
        additionalProperties: false,
      },
    },
  },
  additionalProperties: false,
}

/** The SHA-256 Prepare computed of a file: the view never shows nor changes it. */
const preparedDigest = '9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08'

/** One attachment as the model named it and as Prepare resolved it. */
interface Attached {
  attachment: string
  path: string
  size: number
}

/**
 * An email.send draft from the account "work" as Prepare hands it to the
 * window (E46-1, E46-3): the paths the model wrote in attachments, the
 * files Prepare resolved in attachmentFiles, aligned by index, and the
 * account's limit in the detail attachmentsLimit when told.
 */
function emailDraft(from: string, to: string, attached: readonly Attached[], limit?: string): PendingApproval {
  const args: Record<string, unknown> = { account: 'work', to: [to], subject: 'Q3 report', body: 'The report.' }
  if (attached.length > 0) {
    args['attachments'] = attached.map((a) => a.attachment)
    args['attachmentFiles'] = attached.map((a) => ({ path: a.path, size: a.size, sha256: preparedDigest }))
  }
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-11-29T09:00:00Z',
    tool: 'email.send',
    view: 'email',
    args,
    chain: ['agent:agent'],
    reason: 'policy',
    scopes: ['once'],
    schema: emailSendSchema,
    details: limit === undefined ? { from } : { from, attachmentsLimit: limit },
  }
}

/** The element whose whole text is the given one, however the view splits it in spans. */
function wholeText(text: string) {
  return (_content: string, element: Element | null): boolean =>
    element !== null &&
    element.textContent === text &&
    Array.from(element.children).every((child) => child.textContent !== text)
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  // Answers recorded outside mock state (cleared between steps).
  const answers: { id: string; answer: Answer }[] = []
  let proposed: Record<string, unknown> = {}
  BeforeEachScenario(() => {
    answers.length = 0
    proposed = {}
  })
  const show = (approval: PendingApproval) => {
    proposed = approval.args as Record<string, unknown>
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
  const pendingAttaching = (_ctx: unknown, from: string, to: string, rows: Record<string, string>[]) => {
    show(
      emailDraft(
        from,
        to,
        rows.map((r) => ({ attachment: r['attachment'] ?? '', path: r['path'] ?? '', size: Number(r['size']) })),
      ),
    )
  }
  const attachments = () => within(screen.getByRole('group', { name: 'Attachments' }))
  const attachmentBox = (name: string) => attachments().getByRole('checkbox', { name })
  const click = async (name: string) => {
    await userEvent.click(screen.getByRole('button', { name }))
  }
  const answeredWith = (verdict: string, editedArgs?: Record<string, unknown>) => {
    const answer: Answer = { verdict: verdict as Answer['verdict'], scope: 'once' }
    if (editedArgs !== undefined) {
      answer.editedArgs = editedArgs
    }
    expect(answers).toEqual([{ id: 'a1', answer }])
  }
  const totalReads = (_ctx: unknown, total: string) => {
    expect(attachments().getByText(wholeText(total))).toBeVisible()
  }
  const draftGiven = 'a pending email draft from {string} to {string}, attaching:'

  Scenario('the email approval lists each attachment by name, size and full path', ({ Given, Then, And }) => {
    Given(draftGiven, pendingAttaching)
    Then('the attachments are listed, each checked to be sent:', (_ctx, rows: Record<string, string>[]) => {
      const items = attachments().getAllByRole('listitem')
      expect(items).toHaveLength(rows.length)
      items.forEach((element, i) => {
        const r = rows[i] ?? {}
        const item = within(element)
        expect(item.getByRole('checkbox', { name: r['name'] ?? '' })).toBeChecked()
        expect(item.getByText(r['size'] ?? '')).toBeVisible()
        expect(item.getByText(r['path'] ?? '')).toBeVisible()
      })
    })
    And('the attachments total reads {string}', totalReads)
    And('the attachments offer no way to add a file or change a path', () => {
      expect(attachments().queryAllByRole('textbox')).toEqual([])
      expect(attachments().queryAllByRole('combobox')).toEqual([])
      expect(attachments().queryAllByRole('button')).toEqual([])
      expect(attachments().getAllByRole('checkbox')).toHaveLength(2)
    })
  })

  Scenario('an unchecked attachment is removed from the approved email', ({ Given, When, Then, And }) => {
    Given(draftGiven, pendingAttaching)
    When('I uncheck the attachment {string} and click {string}', async (_ctx, name: string, button: string) => {
      await userEvent.click(attachmentBox(name))
      await click(button)
    })
    Then(
      'the validation is answered {string} with the attachments {string} and the attachment files as proposed',
      (_ctx, verdict: string, kept: string) => {
        answeredWith(verdict, { ...proposed, attachments: [kept], attachmentFiles: proposed['attachmentFiles'] })
      },
    )
    And('the attachments total reads {string}', totalReads)
  })

  Scenario('checking an attachment again puts it back', ({ Given, When, Then }) => {
    Given(draftGiven, pendingAttaching)
    When(
      'I uncheck the attachment {string}, check it again and click {string}',
      async (_ctx, name: string, button: string) => {
        await userEvent.click(attachmentBox(name))
        expect(attachmentBox(name)).not.toBeChecked()
        await userEvent.click(attachmentBox(name))
        await click(button)
      },
    )
    Then('the validation is answered {string} with no edited arguments', (_ctx, verdict: string) => {
      answeredWith(verdict)
    })
  })

  Scenario('every attachment may be removed', ({ Given, When, Then, And }) => {
    Given(draftGiven, pendingAttaching)
    When(
      'I uncheck the attachments {string} and {string} and click {string}',
      async (_ctx, first: string, second: string, button: string) => {
        await userEvent.click(attachmentBox(first))
        await userEvent.click(attachmentBox(second))
        await click(button)
      },
    )
    Then(
      'the validation is answered {string} with no attachment left and the attachment files as proposed',
      (_ctx, verdict: string) => {
        answeredWith(verdict, { ...proposed, attachments: [], attachmentFiles: proposed['attachmentFiles'] })
      },
    )
    And('no attachments total is shown', () => {
      expect(attachments().getAllByRole('checkbox')).toHaveLength(2)
      expect(attachments().queryByText(/\d+ files?\b/)).toBeNull()
    })
  })

  ScenarioOutline("the view warns only near the account's size limit", ({ Given, Then }, variables) => {
    Given(
      'a pending email draft attaching "scan.pdf" of <size> bytes, the account\'s attachments limit being <limit>',
      () => {
        const limit = String(variables['limit'])
        show(
          emailDraft(
            'alice.martin@work.test',
            'bob@example.test',
            [{ attachment: 'scan.pdf', path: '/Users/alice/Documents/scan.pdf', size: Number(variables['size']) }],
            limit === 'unknown' ? undefined : limit,
          ),
        )
      },
    )
    Then('the attachments warning reads <warning>', () => {
      // The attachments block is there in every case: the warning is what varies.
      expect(attachments().getByRole('checkbox', { name: 'scan.pdf' })).toBeChecked()
      const warning = String(variables['warning'])
      if (warning === 'nothing') {
        expect(screen.queryByText(/size limit/i)).toBeNull()
      } else {
        expect(screen.getByText(wholeText(warning))).toBeVisible()
      }
    })
  })

  Scenario('a draft without attachments is unchanged', ({ Given, When, Then, And }) => {
    Given('a pending email draft from {string} to {string}, without attachments', (_ctx, from: string, to: string) => {
      show(emailDraft(from, to, []))
    })
    When('I click {string}', async (_ctx, button: string) => {
      await click(button)
    })
    Then('the validation is answered {string} with no edited arguments', (_ctx, verdict: string) => {
      answeredWith(verdict)
    })
    And('the draft shows no attachments', () => {
      expect(screen.queryByRole('group', { name: 'Attachments' })).toBeNull()
      expect(screen.queryAllByRole('checkbox')).toEqual([])
    })
  })
})
