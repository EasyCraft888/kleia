import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { Notifications } from './components/Notifications'

interface Entry {
  id: string
  source: string
  code: string
  params?: Record<string, string>
  conversation?: string
  view?: string
  at: string
  read: boolean
  validation?: string
}

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state = {
    entries: [] as Entry[],
    native: [] as string[][],
    markedAll: 0,
    opened: [] as string[],
  }
  return {
    state,
    listeners,
    emit(name: string, data?: unknown) {
      listeners.get(name)?.forEach((l) => {
        l({ data })
      })
    },
    service: {
      List: () => Promise.resolve(state.entries),
      MarkRead: () => Promise.resolve(),
      MarkAllRead: () => {
        state.markedAll++
        return Promise.resolve()
      },
      ShowNative: (id: string, title: string, body: string) => {
        state.native.push([id, title, body])
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/notificationcenter', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      const set = backend.listeners.get(name) ?? new Set()
      set.add(listener)
      backend.listeners.set(name, set)
      return () => set.delete(listener)
    },
  },
}))

const feature = await loadFeature('./notifications.feature')

const validation: Entry = {
  id: 'n1',
  source: 'validation',
  code: 'validation.pending',
  params: { tool: 'email.send' },
  conversation: 'c1',
  at: new Date().toISOString(),
  read: false,
  validation: 'a1',
}

const props = {
  onOpen: (entry: { conversation?: string }) => {
    backend.state.opened.push(entry.conversation ?? '')
  },
  onOpenSettings: () => undefined,
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.native = []
    backend.state.markedAll = 0
    backend.state.opened = []
  })

  const openCentre = async () => {
    render(<Notifications {...props} />)
    await userEvent.click(await screen.findByRole('button', { name: /Notifications, 1 validation pending/ }))
  }
  const centre = () => screen.getByRole('dialog')
  const item = (title: string) => within(centre()).getByText(title).closest('li') as HTMLElement
  const offers = (_ctx: unknown, title: string, action: string) => {
    expect(within(item(title)).getByRole('button', { name: action })).toBeVisible()
  }
  const readsAndOffers = (_ctx: unknown, title: string, body: string, action: string) => {
    const row = item(title)
    expect(row.textContent.replace(/\s/g, ' ')).toContain(body)
    expect(within(row).getByRole('button', { name: action })).toBeVisible()
  }
  const opened = async (_ctx: unknown, id: string) => {
    await waitFor(() => {
      expect(backend.state.opened).toEqual([id])
    })
  }

  Background(({ Given, And }) => {
    Given('a validation of "email.send" pending in the conversation "c1"', () => {
      backend.state.entries = [validation]
    })
    And('a budget alert of 16.00 EUR spent out of 20.00 EUR', () => {
      backend.state.entries.push({
        id: 'n2',
        source: 'budget',
        code: 'budget.exceeded',
        params: { spent: '16.00', limit: '20.00', currency: 'EUR' },
        view: 'costs',
        at: new Date().toISOString(),
        read: false,
      })
    })
  })

  Scenario('the bell counts the pending validations', ({ When, Then }) => {
    When('the sidebar bell is shown', () => {
      render(<Notifications {...props} />)
    })
    Then('the bell is labelled {string}', async (_ctx, label: string) => {
      expect(await screen.findByRole('button', { name: label })).toBeVisible()
    })
  })

  Scenario('the centre lists the notifications with their action', ({ When, Then, And }) => {
    When('I open the notification centre', openCentre)
    Then('the notification {string} offers {string}', offers)
    And('the notification {string} reads {string} and offers {string}', readsAndOffers)
  })

  Scenario('filter the validations', ({ When, And, Then }) => {
    When('I open the notification centre', openCentre)
    And('I choose the filter {string}', async (_ctx, name: string) => {
      await userEvent.click(within(centre()).getByRole('radio', { name }))
    })
    Then('only the notification {string} is listed', (_ctx, title: string) => {
      expect(within(centre()).getAllByRole('listitem')).toHaveLength(1)
      expect(item(title)).toBeVisible()
    })
  })

  Scenario('reviewing a validation leads to its conversation', ({ When, And, Then }) => {
    When('I open the notification centre', openCentre)
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(within(centre()).getByRole('button', { name }))
    })
    Then('the conversation {string} is opened', opened)
  })

  Scenario('mark all as read', ({ When, And, Then }) => {
    When('I open the notification centre', openCentre)
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(within(centre()).getByRole('button', { name }))
    })
    Then('every notification is marked as read', () => {
      expect(backend.state.markedAll).toBe(1)
    })
  })

  Scenario(
    'a validation in the background raises a native notification without sensitive content',
    ({ Given, When, Then, And }) => {
      Given('the window is in the background', () => {
        vi.spyOn(document, 'hasFocus').mockReturnValue(false)
        render(<Notifications {...props} />)
      })
      When('a new validation of "email.send" arrives', () => {
        act(() => {
          backend.emit('notifications:added', { ...validation, id: 'n3' })
        })
      })
      Then('a native notification {string} says {string}', async (_ctx, title: string, body: string) => {
        await waitFor(() => {
          expect(backend.state.native).toEqual([['n3', title, body]])
        })
      })
      And('the native notification does not mention {string}', (_ctx, text: string) => {
        expect(backend.state.native.flat().join(' ')).not.toContain(text)
        vi.restoreAllMocks()
      })
    },
  )

  Scenario('clicking the native notification leads to the conversation', ({ When, Then }) => {
    When('the native notification of the validation is clicked', async () => {
      render(<Notifications {...props} />)
      await waitFor(() => {
        expect(backend.listeners.get('notifications:opened')?.size).toBe(1)
      })
      act(() => {
        backend.emit('notifications:opened', validation)
      })
    })
    Then('the conversation {string} is opened', opened)
  })

  Scenario('the centre is translated', ({ When, Then }) => {
    When('I open the notification centre in {string}', async () => {
      renderInLocale(<Notifications {...props} />, 'fr')
      await userEvent.click(await screen.findByRole('button', { name: /Notifications, 1 validation en attente/ }))
    })
    Then('the notification {string} reads {string} and offers {string}', readsAndOffers)
  })
})
