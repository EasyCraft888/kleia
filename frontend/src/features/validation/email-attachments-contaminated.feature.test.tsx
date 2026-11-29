import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import type { ReactElement } from 'react'
import { expect } from 'vitest'
import type { Locale } from '@/shared/i18n/language'
import { renderInLocale } from '@/shared/i18n/testing'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./email-attachments-contaminated.feature')

/** The SHA-256 Prepare computed of a file: the view never shows nor changes it. */
const preparedDigest = '9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08'

/** One attachment as the model named it and as Prepare resolved it (E46-1, E46-4). */
interface Attached {
  attachment: string
  path: string
  downloaded: boolean
}

/**
 * An email.send draft from the account "work" as the core hands it to the
 * window: once-only, so offered "once" alone (ADR 0005); contaminated when
 * the conversation holds external content (ADR 0048), with the reason
 * 'policy' as email.send's default rule asks it, contaminated or not. attachmentFiles is
 * what Prepare resolved, a downloaded file marked `downloaded: true`.
 */
function emailDraft(attached: readonly Attached[], contaminated: boolean): PendingApproval {
  const args: Record<string, unknown> = {
    account: 'work',
    to: ['bob@example.test'],
    subject: 'Q3 report',
    body: 'The report.',
  }
  if (attached.length > 0) {
    args['attachments'] = attached.map((a) => a.attachment)
    args['attachmentFiles'] = attached.map((a) => ({
      path: a.path,
      size: 1024,
      sha256: preparedDigest,
      ...(a.downloaded ? { downloaded: true } : {}),
    }))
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
    contaminated,
    scopes: ['once'],
    details: { from: 'alice.martin@work.test', attachmentsLimit: '20971520' },
  }
}

/** report.pdf in the user's Documents folder, not downloaded. */
const report: Attached = { attachment: 'report.pdf', path: '/Users/alice/Documents/report.pdf', downloaded: false }

/** The element whose whole text is the given one, however the view splits it in spans. */
function wholeText(text: string) {
  return (_content: string, element: Element | null): boolean =>
    element !== null &&
    element.textContent === text &&
    Array.from(element.children).every((child) => child.textContent !== text)
}

describeFeature(feature, ({ Scenario }) => {
  const dialog = (approval: PendingApproval): ReactElement => (
    <TooltipProvider>
      <ValidationDialog queue={[approval]} onAnswer={() => undefined} />
    </TooltipProvider>
  )
  const attachments = () => within(screen.getByRole('group', { name: /^(Attachments|Pièces jointes)$/ }))
  const attachmentsWarn = (_ctx: unknown, text: string) => {
    expect(attachments().getByText(wholeText(text))).toBeVisible()
  }
  const noFilesCheck = () => {
    expect(screen.queryByText(/check that you meant to send these files/)).toBeNull()
  }
  const contaminationWarning = () => {
    const statuses = screen.getAllByRole('status').map((s) => s.textContent)
    expect(statuses.some((s) => s.includes('contains external content that may try to steer the assistant'))).toBe(true)
  }
  const pendingContaminated = (_ctx: unknown, name: string) => {
    render(dialog(emailDraft([{ ...report, attachment: name }], true)))
  }
  /** The row of an attachment, by the file name it shows. */
  const row = (name: string) => {
    const found = attachments()
      .getAllByRole('listitem')
      .find((li) => within(li).queryByText(name) !== null)
    if (found === undefined) {
      throw new Error(`no attachment row shows ${name}`)
    }
    return within(found)
  }
  /** A flag tells "downloaded", in visible text, an accessible label or a tooltip title. */
  const flaggedDownloaded = (name: string) => {
    const r = row(name)
    return (
      r.queryAllByText(/downloaded/i).length +
        r.queryAllByLabelText(/downloaded/i).length +
        r.queryAllByTitle(/downloaded/i).length >
      0
    )
  }

  Scenario('in a contaminated conversation, a draft with attachments warns about the files', ({ Given, Then, And }) => {
    Given('a pending email draft attaching {string}, in a contaminated conversation', pendingContaminated)
    Then('the attachments warn {string}', attachmentsWarn)
    And(
      'a warning says the conversation contains external content that may try to steer the assistant',
      contaminationWarning,
    )
  })

  Scenario('in a clean conversation, a draft with attachments does not warn about the files', ({ Given, Then }) => {
    Given('a pending email draft attaching {string}, in a clean conversation', (_ctx, name: string) => {
      render(dialog(emailDraft([{ ...report, attachment: name }], false)))
    })
    Then('no text asks to check the files to send', () => {
      // The attachments are listed: only the warning is absent.
      expect(attachments().getAllByRole('listitem')).toHaveLength(1)
      noFilesCheck()
    })
  })

  Scenario(
    'in a contaminated conversation, a draft without attachments has no attachment warning',
    ({ Given, Then, And }) => {
      Given('a pending email draft without attachments, in a contaminated conversation', () => {
        render(dialog(emailDraft([], true)))
      })
      Then('no text asks to check the files to send', noFilesCheck)
      And(
        'a warning says the conversation contains external content that may try to steer the assistant',
        contaminationWarning,
      )
    },
  )

  Scenario('a downloaded file is flagged in its row, the others are not', ({ Given, Then, And }) => {
    Given('a pending email draft in a clean conversation, attaching:', (_ctx, rows: Record<string, string>[]) => {
      render(
        dialog(
          emailDraft(
            rows.map((r) => ({
              attachment: r['attachment'] ?? '',
              path: r['path'] ?? '',
              downloaded: r['downloaded'] === 'yes',
            })),
            false,
          ),
        ),
      )
    })
    Then('the row of {string} is flagged as downloaded', (_ctx, name: string) => {
      expect(flaggedDownloaded(name)).toBe(true)
    })
    And('the row of {string} is not flagged as downloaded', (_ctx, name: string) => {
      expect(flaggedDownloaded(name)).toBe(false)
    })
  })

  Scenario(
    'the email approval offers "Yes, this time" only, even in a contaminated conversation',
    ({ Given, Then }) => {
      Given('a pending email draft attaching {string}, in a contaminated conversation', pendingContaminated)
      Then('the only choice reads {string}', (_ctx, choice: string) => {
        const group = screen.getByLabelText('Scope')
        expect(Array.from(group.querySelectorAll('[role="radio"]')).map((r) => r.textContent)).toEqual([choice])
        expect(screen.queryByText(/always/i)).toBeNull()
      })
    },
  )

  Scenario('the attachment warning is translated', ({ Given, Then }) => {
    Given(
      'a pending email draft attaching {string}, in a contaminated conversation, shown in {string}',
      (_ctx, name: string, locale: string) => {
        renderInLocale(dialog(emailDraft([{ ...report, attachment: name }], true)), locale as Locale)
      },
    )
    Then('the attachments warn {string}', attachmentsWarn)
  })
})
