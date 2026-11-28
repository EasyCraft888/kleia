import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ProjectPage, SECTIONS } from './index'

// Kleia's side: the project (wails.ProjectService), the user's search
// scopes (ConversationSettingsService.Scopes, KnowledgeService.CreateScope).
const backend = vi.hoisted(() => {
  const state = {
    scope: '',
    scopes: [] as { id: string; name: string; default: boolean }[],
    calls: [] as string[],
  }
  return {
    state,
    // The Background, which sets the scopes, runs before BeforeEachScenario.
    reset() {
      state.scope = ''
      state.calls = []
    },
    projects: {
      Get: (id: string) =>
        Promise.resolve({
          id,
          name: 'Acme',
          archived: false,
          scope: state.scope,
          folders: [],
          instructions: '',
          provider: '',
          model: '',
          createdAt: '2026-11-27T09:00:00Z',
          updatedAt: '2026-11-27T09:00:00Z',
        }),
      SetScope: (id: string, scope: string) => {
        state.calls.push(`scope ${id} ${scope}`)
        state.scope = scope
        return Promise.resolve()
      },
    },
    settings: { Scopes: () => Promise.resolve(state.scopes) },
    knowledge: {
      CreateScope: (name: string) => {
        state.calls.push(`create ${name}`)
        state.scopes = [...state.scopes, { id: 's-new', name, default: false }]
        return Promise.resolve({ id: 's-new', name, sources: [], emails: [], contacts: [] })
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.projects)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice',
  () => backend.settings,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice', () => backend.knowledge)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./scope-section.feature')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.reset()
    user = userEvent.setup()
  })

  const picker = () => screen.findByRole('combobox', { name: 'Search scope of the project' })
  const openSection = async () => {
    const scope = SECTIONS.filter((s) => s.id === 'scope')
    render(<ProjectPage projectId="p1" sections={scope} />)
    expect(await screen.findByRole('region', { name: 'Search scope' })).toBeVisible()
  }
  const savedAs = async (_ctx: unknown, scope: string) => {
    await waitFor(() => {
      expect(backend.state.calls.at(-1)).toBe(`scope p1 ${scope}`)
    })
  }

  Background(({ Given, And }) => {
    Given('the project "Acme"', () => undefined)
    And('the search scopes "Everything", the default, and "Apollo"', () => {
      backend.state.scopes = [
        { id: 's-all', name: 'Everything', default: true },
        { id: 's-apollo', name: 'Apollo', default: false },
      ]
    })
  })

  Scenario('pick a scope for the project, then go back to the default', ({ When, Then }) => {
    When('I open the Scope section of the project', openSection)
    Then(
      'the project scope picker offers {string}, {string} and {string}',
      async (_ctx: unknown, ...names: string[]) => {
        const options = within(await picker()).getAllByRole('option')
        expect(options.map((o) => o.textContent)).toEqual(names)
      },
    )
    When('I pick the project scope {string}', async (_ctx, name: string) => {
      await user.selectOptions(await picker(), name)
    })
    Then('the scope of the project is saved as {string}', savedAs)
    When('I pick the project scope "Use my default (Everything)"', async () => {
      await waitFor(async () => {
        expect(await picker()).toHaveValue('s-apollo')
      })
      await user.selectOptions(await picker(), 'Use my default (Everything)')
    })
    Then('the scope of the project is saved as ""', async () => {
      await savedAs(undefined, '')
    })
  })

  Scenario('create a scope for the project', ({ When, And, Then }) => {
    When('I open the Scope section of the project', openSection)
    And('I click {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name }))
    })
    Then('a search scope named {string} is created', async (_ctx, name: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toContain(`create ${name}`)
      })
    })
    And('the scope of the project is saved as {string}', savedAs)
  })

  Scenario('a deleted project scope is reported', ({ Given, When, Then, And }) => {
    Given("the project's scope was deleted since", () => {
      backend.state.scope = 's-gone'
    })
    When('I open the Scope section of the project', openSection)
    Then('the section shows {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    And('the project scope picker shows {string}', async (_ctx, name: string) => {
      const select = (await picker()) as HTMLSelectElement
      expect(select.selectedOptions[0]?.textContent).toBe(name)
    })
  })
})
