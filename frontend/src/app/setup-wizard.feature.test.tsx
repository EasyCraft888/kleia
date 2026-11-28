import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { App } from './App'

// The setup wizard in the app (E38-15), over a fake SetupService and the
// settings the General section reads; every other binding call never
// settles (test/setup.ts).

const backend = vi.hoisted(() => {
  const state = { needed: false, completed: 0 }
  return {
    state,
    setup: {
      Status: () => Promise.resolve({ needed: state.needed, completed: !state.needed, missing: [] }),
      Complete: () => {
        state.completed++
        return Promise.resolve()
      },
    },
    settings: {
      Get: () =>
        Promise.resolve({
          providers: [],
          defaultModel: '',
          permissions: [],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          language: '',
          safeMode: false,
        }),
      Modules: () => Promise.resolve([]),
    },
    models: { List: () => Promise.resolve([]) },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/setupservice', () => backend.setup)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./setup-wizard.feature')

const needed = (on: boolean) => () => {
  backend.state.needed = on
}

const starts = async () => {
  render(<App />)
  // The help panel is open at startup: the app has rendered.
  await screen.findByRole('navigation', { name: 'Help contents' })
}

const wizardShown = async () => {
  await screen.findByRole('heading', { level: 1, name: 'Set up Kleia' })
  expect(
    within(screen.getByRole('main')).getByRole('heading', { level: 2, name: 'Your conversation model' }),
  ).toBeVisible()
}

const wizardHidden = async () => {
  await waitFor(() => {
    expect(screen.queryByRole('heading', { level: 2, name: 'Your conversation model' })).toBeNull()
  })
}

const chatShown = () => {
  expect(screen.getByRole('heading', { level: 1, name: 'New conversation' })).toBeVisible()
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.needed = false
    backend.state.completed = 0
  })

  Scenario('the wizard opens at startup when the setup lacks something', ({ Given, When, Then }) => {
    Given('the setup service says the setup is needed', needed(true))
    When('the application starts', starts)
    Then('the central area shows the setup wizard under the title "Set up Kleia"', wizardShown)
  })

  Scenario(
    'the wizard does not open once everything is set or the user went through it',
    ({ Given, When, Then, And }) => {
      Given('the setup service says the setup is not needed', needed(false))
      When('the application starts', starts)
      Then('the setup wizard is not shown', wizardHidden)
      And('the central area shows the conversation "New conversation"', chatShown)
    },
  )

  Scenario('going through the wizard returns to the chat', ({ Given, When, Then, And }) => {
    Given('the setup service says the setup is needed', needed(true))
    When('the application starts', starts)
    And('I click "Skip the setup" in the wizard', async () => {
      await userEvent.click(await screen.findByRole('button', { name: 'Skip the setup' }))
    })
    Then('the setup wizard is not shown', async () => {
      await wizardHidden()
      expect(backend.state.completed).toBe(1)
    })
    And('the central area shows the conversation "New conversation"', chatShown)
  })

  Scenario('the settings reopen the wizard', ({ Given, When, Then, And }) => {
    Given('the setup service says the setup is not needed', needed(false))
    When('the application starts', starts)
    And('I open the settings and click "Open the setup wizard"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Settings' }))
      await userEvent.click(await screen.findByRole('button', { name: 'Open the setup wizard' }))
    })
    Then('the central area shows the setup wizard under the title "Set up Kleia"', wizardShown)
  })
})
