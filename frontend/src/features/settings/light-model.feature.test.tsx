import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// The Wails LightModelService (F15-2): View, SetChoice and SetSwitch, as
// the Go acceptance scenarios of features/settings/light_model.feature
// drive them. A saved choice is what the next View returns.
const backend = vi.hoisted(() => {
  const state = {
    providers: [] as string[],
    provider: '',
    model: '',
    toolkitOffers: false,
    calls: [] as [string, unknown[]][],
  }
  const effective = () =>
    state.provider !== ''
      ? { provider: state.provider, model: state.model }
      : state.toolkitOffers
        ? { provider: 'kleia_toolkit', model: '' }
        : { provider: '', model: '' }
  const switchView = () => ({ on: state.toolkitOffers && effective().provider === 'kleia_toolkit', explicit: false })
  return {
    state,
    lightModel: {
      View: () =>
        Promise.resolve({
          provider: state.provider,
          model: state.model,
          providers: state.providers,
          toolkitAdvertises: state.toolkitOffers,
          toolkitOffers: state.toolkitOffers,
          effectiveProvider: effective().provider,
          effectiveModel: effective().model,
          switches: { suggestions: switchView(), titles: switchView(), commandSummaries: switchView() },
        }),
      SetChoice: (choice: { provider: string; model: string }) => {
        state.calls.push(['setChoice', [choice]])
        state.provider = choice.provider
        state.model = choice.model
        return Promise.resolve()
      },
      SetSwitch: (...args: unknown[]) => {
        state.calls.push(['setSwitch', args])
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

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lightmodelservice', () => backend.lightModel)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./light-model.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

async function openSection() {
  const name = 'Light model'
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('combobox', { name: 'Provider' })
}

const picker = () => screen.getByRole<HTMLSelectElement>('combobox', { name: 'Provider' })

const pickerShows = (label: string) => () => {
  expect(picker().selectedOptions[0]).toHaveTextContent(label)
}

const shows = (text: string) => () => {
  expect(screen.getByText(text)).toBeVisible()
}

const switchIs = (name: string, state: 'on' | 'off', enabled: 'enabled' | 'disabled') => () => {
  const control = screen.getByRole('switch', { name })
  expect(control).toHaveAttribute('aria-checked', state === 'on' ? 'true' : 'false')
  if (enabled === 'enabled') {
    expect(control).toBeEnabled()
  } else {
    expect(control).toBeDisabled()
  }
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
    backend.state.provider = ''
    backend.state.model = ''
    backend.state.toolkitOffers = false
  })

  Background(({ Given }) => {
    Given('the configured provider "lmstudio"', () => {
      backend.state.providers = ['lmstudio']
    })
  })

  Scenario('the Kleia toolkit is preselected when it offers a light model', ({ Given, When, Then, And }) => {
    Given('the Kleia toolkit offers a light model', () => {
      backend.state.toolkitOffers = true
    })
    When('I open the section "Light model"', openSection)
    Then('the provider picker shows "Kleia toolkit"', pickerShows('Kleia toolkit'))
    And('the provider picker offers "Kleia toolkit" and "lmstudio"', () => {
      expect(
        within(picker())
          .getAllByRole('option')
          .map((option) => option.textContent),
      ).toEqual(['Kleia toolkit', 'lmstudio'])
    })
    And('the switch "Suggest my next message" is on and enabled', switchIs('Suggest my next message', 'on', 'enabled'))
  })

  Scenario('without a light model, the switches are disabled with a hint', ({ When, Then, And }) => {
    When('I open the section "Light model"', openSection)
    Then('the provider picker shows "None"', pickerShows('None'))
    And('the section shows "Choose a light model to turn these on."', shows('Choose a light model to turn these on.'))
    And(
      'the switch "Suggest my next message" is off and disabled',
      switchIs('Suggest my next message', 'off', 'disabled'),
    )
    And(
      'the switch "Title my conversations" is off and disabled',
      switchIs('Title my conversations', 'off', 'disabled'),
    )
    And(
      'the switch "Summarize the commands to confirm" is off and disabled',
      switchIs('Summarize the commands to confirm', 'off', 'disabled'),
    )
  })

  Scenario('each switch says what it sends', ({ When, Then, And }) => {
    When('I open the section "Light model"', openSection)
    Then(
      'the section shows "Sends the last message and the last reply of the conversation to the light model."',
      shows('Sends the last message and the last reply of the conversation to the light model.'),
    )
    And(
      'the section shows "Sends the first message and the first reply of a conversation to the light model."',
      shows('Sends the first message and the first reply of a conversation to the light model.'),
    )
    And(
      'the section shows "Sends the command to confirm to the light model."',
      shows('Sends the command to confirm to the light model.'),
    )
  })

  Scenario('the user chooses a provider and its model, then turns a switch on', ({ When, Then, And }) => {
    When('I open the section "Light model"', openSection)
    And('I choose "lmstudio" with the model "qwen3-4b" and save', async () => {
      await userEvent.selectOptions(picker(), 'lmstudio')
      await userEvent.type(screen.getByRole('textbox', { name: 'Model' }), 'qwen3-4b')
      await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    })
    Then('the light model is saved with the provider "lmstudio" and the model "qwen3-4b"', async () => {
      await waitFor(() => {
        expect(calls('setChoice')).toEqual([[{ provider: 'lmstudio', model: 'qwen3-4b' }]])
      })
    })
    When('I turn on "Title my conversations"', async () => {
      const control = await screen.findByRole('switch', { name: 'Title my conversations' })
      await waitFor(() => {
        expect(control).toBeEnabled()
      })
      await userEvent.click(control)
    })
    Then('the switch "titles" is saved on', async () => {
      await waitFor(() => {
        expect(calls('setSwitch')).toEqual([['titles', true]])
      })
    })
  })
})
