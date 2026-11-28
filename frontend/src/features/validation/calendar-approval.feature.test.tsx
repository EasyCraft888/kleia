import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import type { ReactElement } from 'react'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { PendingApproval } from './api/approvals'
import { ValidationDialog } from './components/ValidationDialog'

const feature = await loadFeature('./calendar-approval.feature')

/** A calendar write as the backend prepares it (internal/modules/calendar/write.go). */
function calendarWrite(tool: string, details: Record<string, string>): PendingApproval {
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-11-30T08:00:00Z',
    tool,
    view: 'calendar',
    args: { id: 'work.aaaaaaaaaaaaaaaa:ev-1', apply: details['apply'] ?? '' },
    chain: ['agent:agent'],
    reason: 'policy',
    scopes: ['once'],
    details,
  }
}

function recurring(tool: string, title: string, calendar: string, apply: string): PendingApproval {
  return calendarWrite(tool, {
    eventTitle: title,
    eventStart: '2026-11-30T10:00:00+01:00',
    eventAllDay: 'false',
    eventCalendar: calendar,
    eventRecurring: 'true',
    apply,
  })
}

const dialog = (queue: PendingApproval[]): ReactElement => (
  <TooltipProvider>
    <ValidationDialog queue={queue} onAnswer={() => undefined} />
  </TooltipProvider>
)

const change = () => within(screen.getByRole('region', { name: /event|événement/i }))

describeFeature(feature, ({ Scenario }) => {
  const titled = (_ctx: unknown, title: string) => {
    expect(screen.getByRole('dialog')).toHaveAccessibleName(title)
  }
  const reads = (_ctx: unknown, sentence: string) => {
    expect(change().getByText(sentence)).toBeInTheDocument()
  }
  const showsCalendar = (_ctx: unknown, name: string) => {
    expect(change().getByText(name)).toBeInTheDocument()
  }
  const pendingRecurring = (_ctx: unknown, tool: string, title: string, calendar: string, apply: string) => {
    render(dialog([recurring(tool, title, calendar, apply)]))
  }

  Scenario('deleting a whole series says so plainly', ({ Given, Then, And }) => {
    Given('a pending {string} of the recurring event {string} in {string}, applied to the {string}', pendingRecurring)
    Then('the dialog is titled {string}', titled)
    And('the calendar change reads {string}', reads)
    And('the calendar change shows the calendar {string}', showsCalendar)
    And('the approve button reads {string}', (_ctx, label: string) => {
      expect(screen.getByRole('button', { name: label })).toBeInTheDocument()
    })
  })

  Scenario('changing one occurrence says the rest of the series stays', ({ Given, Then }) => {
    Given('a pending {string} of the recurring event {string} in {string}, applied to the {string}', pendingRecurring)
    Then('the calendar change reads {string}', reads)
  })

  Scenario('moving a whole series in time says it keeps its first date', ({ Given, Then }) => {
    Given(
      'a pending {string} of the recurring event {string} in {string}, applied to the {string}, moved to 9am',
      (_ctx, tool: string, title: string, calendar: string, apply: string) => {
        const approval = recurring(tool, title, calendar, apply)
        approval.args = {
          ...(approval.args as Record<string, unknown>),
          patch: { start: '2026-11-30T09:00:00+01:00', end: '2026-11-30T09:30:00+01:00' },
        }
        render(dialog([approval]))
      },
    )
    Then('the calendar change reads {string}', reads)
  })

  Scenario('a new all-day event goes to the default calendar', ({ Given, Then, And }) => {
    Given(
      'a pending {string} of the all-day event {string} on {any}',
      (_ctx, tool: string, title: string, day: string) => {
        render(
          dialog([calendarWrite(tool, { eventTitle: title, eventStart: day, eventAllDay: 'true', eventCalendar: '' })]),
        )
      },
    )
    Then('the dialog is titled {string}', titled)
    And('the calendar change reads {string}', reads)
    And('the calendar change starts {string}', (_ctx, start: string) => {
      expect(change().getByText(start)).toBeInTheDocument()
    })
    And('the calendar change shows the calendar {string}', showsCalendar)
  })

  Scenario('the calendar change is translated', ({ Given, Then, And }) => {
    Given(
      'a pending {string} of the recurring event {string} in {string}, applied to the {string}, shown in "fr"',
      (_ctx, tool: string, title: string, calendar: string, apply: string) => {
        renderInLocale(dialog([recurring(tool, title, calendar, apply)]), 'fr')
      },
    )
    Then('the dialog is titled {string}', titled)
    And('the calendar change reads {string}', reads)
  })
})
