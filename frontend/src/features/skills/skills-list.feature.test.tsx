import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SkillsSection } from './index'

// A skill as the SkillsService binding returns it (wails.SkillView).
interface SkillView {
  name: string
  description: string
  version: string
  enabled: boolean
  origin: string
  source: string
  importedAt: string
  allowedTools: string[]
  resources: string[]
}

// Kleia's side: the SkillsService binding (List, SetEnabled, Delete).
const backend = vi.hoisted(() => {
  const state = {
    skills: [] as SkillView[],
    failures: new Map<string, string>(),
    enabled: [] as string[],
    deleted: [] as string[],
  }
  const refuse = (code: string, name: string) => Promise.reject(new Error(code, { cause: { code, params: { name } } }))
  return {
    state,
    service: {
      List: () => Promise.resolve(state.skills.map((s) => ({ ...s }))),
      SetEnabled: (name: string, enabled: boolean) => {
        const code = state.failures.get(name)
        if (code !== undefined) {
          return refuse(code, name)
        }
        state.enabled.push(`${name}=${String(enabled)}`)
        state.skills = state.skills.map((s) => (s.name === name ? { ...s, enabled } : s))
        return Promise.resolve()
      },
      Delete: (name: string) => {
        state.deleted.push(name)
        state.skills = state.skills.filter((s) => s.name !== name)
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/skillsservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./skills-list.feature')

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

function holds(_ctx: unknown, rows: Record<string, string>[]) {
  backend.state.skills = rows.map((r) => ({
    name: cell(r, 'name'),
    description: cell(r, 'description'),
    version: '',
    enabled: cell(r, 'enabled') === 'yes',
    origin: cell(r, 'origin'),
    source: cell(r, 'source'),
    importedAt: cell(r, 'imported at'),
    allowedTools: [],
    resources: [],
  }))
}

function open(_ctx?: unknown, language: 'en' | 'fr' = 'en') {
  renderInLocale(<SkillsSection />, language)
}

const card = (name: string) => screen.findByLabelText(name, { exact: true, selector: '[data-slot=card]' })
const dialog = () => screen.queryByRole('alertdialog') ?? screen.getByRole('dialog')

describeFeature(feature, ({ BeforeEachScenario, Scenario, ScenarioOutline }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.skills = []
    backend.state.failures.clear()
    backend.state.enabled = []
    backend.state.deleted = []
    user = userEvent.setup()
  })

  const switchOf = (name: string) => screen.findByRole('switch', { name: `Enable the skill ${name}` })
  const isOn = async (_ctx: unknown, name: string, word = 'enabled') => {
    await switchOf(name)
    await waitFor(() => {
      expect(screen.getByRole('switch', { name: `Enable the skill ${name}` })).toHaveAttribute(
        'aria-checked',
        word === 'enabled' ? 'true' : 'false',
      )
    })
  }
  const switchOn = async (_ctx: unknown, name: string) => {
    await user.click(await switchOf(name))
  }

  Scenario('the list shows the name, description and origin of each skill', ({ Given, When, Then, And }) => {
    Given('Kleia holds the skills', holds)
    When('the user opens the skills', open)
    Then('the skill {string} shows {string} and {string}', async (_ctx, name: string, desc: string, origin: string) => {
      const shown = within(await card(name))
      expect(shown.getByText(desc)).toBeVisible()
      expect(shown.getByText(origin)).toBeVisible()
    })
    And('the skill {string} shows {string} and {string}', async (_ctx, name: string, desc: string, origin: string) => {
      const shown = within(await card(name))
      expect(shown.getByText(desc)).toBeVisible()
      expect(shown.getByText(origin)).toBeVisible()
    })
    And('the skill {string} is enabled', (ctx, name: string) => isOn(ctx, name, 'enabled'))
    And('the skill {string} is disabled', (ctx, name: string) => isOn(ctx, name, 'disabled'))
  })

  Scenario('the switch enables a skill through Kleia', ({ Given, When, Then, And }) => {
    Given('Kleia holds the skills', holds)
    And('the user opened the skills', open)
    When('the user switches on the skill {string}', switchOn)
    Then('Kleia was asked to enable the skill {string}', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(backend.state.enabled).toEqual([`${name}=true`])
      })
    })
    And('the skill {string} is enabled', (ctx, name: string) => isOn(ctx, name, 'enabled'))
  })

  Scenario('deleting a skill asks for confirmation first', ({ Given, When, Then, And }) => {
    Given('Kleia holds the skills', holds)
    And('the user opened the skills', open)
    When('the user clicks delete on the skill {string}', async (_ctx, name: string) => {
      await user.click(within(await card(name)).getByRole('button', { name: `Delete the skill ${name}` }))
    })
    Then('a confirmation {string} is shown', (_ctx, title: string) => {
      expect(within(dialog()).getByText(title)).toBeVisible()
    })
    And('no skill is deleted yet', () => {
      expect(backend.state.deleted).toEqual([])
    })
    When('the user confirms with {string}', async (_ctx, name: string) => {
      await user.click(within(dialog()).getByRole('button', { name }))
    })
    Then('Kleia was asked to delete the skill {string}', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(backend.state.deleted).toEqual([name])
      })
    })
    And('the section shows {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
  })

  ScenarioOutline('without any skill, the section explains what a skill is', ({ Given, When, Then }, variables) => {
    Given('Kleia holds no skill', () => {
      backend.state.skills = []
    })
    When('the user opens the skills in {string}', () => {
      open(undefined, variables['language'] === 'fr' ? 'fr' : 'en')
    })
    Then('the section shows {string}', async () => {
      expect(await screen.findByText(String(variables['text']))).toBeVisible()
    })
  })

  Scenario('a refusal is shown from its error code', ({ Given, When, Then, And }) => {
    Given('Kleia holds the skills', holds)
    And('enabling the skill {string} fails with the code {string}', (_ctx, name: string, code: string) => {
      backend.state.failures.set(name, code)
    })
    And('the user opened the skills', open)
    When('the user switches on the skill {string}', switchOn)
    Then('the error {string} is shown', async (_ctx, message: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(message)
    })
  })
})
