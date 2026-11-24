import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import type { NotificationEntry } from '../api/notifications'
import { NotificationCenter } from './NotificationCenter'

const now = new Date()

const toConversation: NotificationEntry = {
  id: 'n1',
  source: 'validation',
  code: 'validation.pending',
  params: { tool: 'email.send' },
  conversation: 'c1',
  at: now.toISOString(),
  read: false,
  validation: 'a1',
}

const toSchedules: NotificationEntry = {
  id: 'n2',
  source: 'schedules',
  code: 'schedule.due',
  params: { schedule: 's1' },
  view: 'schedules',
  at: now.toISOString(),
  read: false,
}

// Where the keyboard focus lands once an entry of the centre is opened.
function renderCentre(entry: NotificationEntry) {
  render(
    <>
      <NotificationCenter
        entries={[entry]}
        pendingValidations={0}
        now={now}
        onOpen={(e) => {
          // A view that focuses its target, as the schedules panel does.
          if (e.view === 'schedules') {
            screen.getByRole('button', { name: 'Scheduled line' }).focus()
          }
        }}
        onMarkAllRead={() => undefined}
        onOpenSettings={() => undefined}
      />
      <button type="button">Scheduled line</button>
    </>,
  )
  return screen.getByRole('button', { name: /^Notifications/ })
}

describe('NotificationCenter focus', () => {
  it('gives the focus back to the bell when a conversation entry is opened', async () => {
    const bell = renderCentre(toConversation)
    await userEvent.click(bell)
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Review' }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    expect(bell).toHaveFocus()
  })

  it('leaves the focus on the line the schedules panel focused', async () => {
    const bell = renderCentre(toSchedules)
    await userEvent.click(bell)
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Open' }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    expect(screen.getByRole('button', { name: 'Scheduled line' })).toHaveFocus()
  })
})
