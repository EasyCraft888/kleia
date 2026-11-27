import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import type { ReactElement } from 'react'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./contacts-approval.feature')

/** A contact write as the backend prepares it (internal/modules/contacts/write.go). */
function contactWrite(tool: string, name: string, account: string, fields: string): PendingApproval {
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-11-30T08:00:00Z',
    tool,
    view: 'contacts',
    args: { id: `${account}.aaaaaaaaaaaaaaaa:c1`, account, version: 'v1' },
    chain: ['agent:agent'],
    reason: 'policy',
    scopes: ['once', 'session'],
    details: { contactName: name, contactAccount: account, contactFields: fields },
  }
}

const dialog = (queue: PendingApproval[]): ReactElement => (
  <TooltipProvider>
    <ValidationDialog queue={queue} onAnswer={() => undefined} />
  </TooltipProvider>
)

const change = () => within(screen.getByRole('region', { name: /contact/i }))

describeFeature(feature, ({ Scenario }) => {
  const pending = (_ctx: unknown, tool: string, name: string, account: string, fields: string) => {
    render(dialog([contactWrite(tool, name, account, fields)]))
  }
  const titled = (_ctx: unknown, title: string) => {
    expect(screen.getByRole('dialog')).toHaveAccessibleName(title)
  }
  const reads = (_ctx: unknown, sentence: string) => {
    expect(change().getByText(sentence)).toBeInTheDocument()
  }
  const lists = (_ctx: unknown, fields: string) => {
    expect(change().getByText(fields)).toBeInTheDocument()
  }
  const approveReads = (_ctx: unknown, label: string) => {
    expect(screen.getByRole('button', { name: label })).toBeInTheDocument()
  }

  Scenario('changing a contact names it, its account and its fields', ({ Given, Then, And }) => {
    Given('a pending {string} of the contact {string} in {string}, setting {string}', pending)
    Then('the dialog is titled {string}', titled)
    And('the contact change reads {string}', reads)
    And('the contact change lists the fields {string}', lists)
    And('the contact change says {string}', reads)
    And('the contact change also says {string}', reads)
    And('the approve button reads {string}', approveReads)
  })

  Scenario('adding a contact names the account it goes to', ({ Given, Then, And }) => {
    Given('a pending {string} of the contact {string} in {string}, setting {string}', pending)
    Then('the dialog is titled {string}', titled)
    And('the contact change reads {string}', reads)
    And('the contact change lists the fields {string}', lists)
    And('the approve button reads {string}', approveReads)
  })

  Scenario('the contact change is translated', ({ Given, Then, And }) => {
    Given(
      'a pending {string} of the contact {string} in {string}, setting {string}, shown in "fr"',
      (_ctx, tool: string, name: string, account: string, fields: string) => {
        renderInLocale(dialog([contactWrite(tool, name, account, fields)]), 'fr')
      },
    )
    Then('the dialog is titled {string}', titled)
    And('the contact change reads {string}', reads)
    And('the contact change lists the fields {string}', lists)
  })
})
