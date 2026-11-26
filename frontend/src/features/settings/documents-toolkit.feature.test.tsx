import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// "Use the Kleia toolkit" in the Documents section (E38-5), over a fake
// DocumentsService: View returns the types with the ids of their modules
// and the modules with their state, remote flag and consent; SetRoutes and
// Consent are recorded, in order.

interface ModuleView {
  id: string
  remote: boolean
  state: string
  consented: boolean
}

const backend = vi.hoisted(() => {
  const state = {
    modules: [] as ModuleView[],
    routes: {} as Record<string, string[]>,
    calls: [] as [string, unknown[]][],
  }
  const record =
    (name: string) =>
    (...args: unknown[]) => {
      state.calls.push([name, args])
      return Promise.resolve()
    }
  return {
    state,
    documents: {
      View: () =>
        Promise.resolve({
          types: ['pdf', 'image', 'office', 'other'].map((type) => ({ type, modules: state.routes[type] ?? [] })),
          modules: state.modules,
        }),
      SetRoutes: record('setRoutes'),
      Consent: record('consent'),
      Reset: record('reset'),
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

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/documentsservice', () => backend.documents)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./documents-toolkit.feature')

const list = (value: string) =>
  value
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s !== '')

const modulesOf = (table: Record<string, string>[]) => {
  backend.state.modules = table.map((r) => ({
    id: r['module'] ?? '',
    remote: r['where'] === 'remote',
    state: r['state'] ?? '',
    consented: r['consented'] === 'yes',
  }))
}

async function openSection() {
  const name = 'Documents'
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('list', { name: 'PDF' })
}

const click = async (_ctx: unknown, name: string) => {
  await userEvent.click(screen.getByRole('button', { name }))
}

const clickInDialog = async (_ctx: unknown, name: string) => {
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }))
}

/** Every type of the section sent to id alone. */
const everyType = (id: string) => ({ pdf: [id], image: [id], office: [id], other: [id] })

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
  })

  Background(({ Given }) => {
    Given('the routing table:', (_ctx, table: Record<string, string>[]) => {
      backend.state.routes = Object.fromEntries(table.map((r) => [r['type'] ?? '', list(r['modules'] ?? '')]))
    })
  })

  const savedWithNoConsent = async (_ctx: unknown, id: string) => {
    await waitFor(() => {
      expect(backend.state.calls).toEqual([['setRoutes', [everyType(id)]]])
    })
  }

  Scenario(
    'with the toolkit on this computer, "Use the Kleia toolkit" sends every type to it with no question',
    ({ Given, When, And, Then }) => {
      Given('the document analysis modules:', (_ctx, table: Record<string, string>[]) => {
        modulesOf(table)
      })
      When('I open the section "Documents"', openSection)
      And('I click {string}', click)
      Then('no dialog asks for a consent', () => {
        expect(screen.queryByRole('dialog')).toBeNull()
      })
      And('the table is saved with every type sent to {string}, with no consent recorded', savedWithNoConsent)
    },
  )

  Scenario(
    'with the toolkit on another host, "Use the Kleia toolkit" says the documents leave the computer before saving',
    ({ Given, When, And, Then }) => {
      Given('the document analysis modules:', (_ctx, table: Record<string, string>[]) => {
        modulesOf(table)
      })
      When('I open the section "Documents"', openSection)
      And('I click {string}', click)
      Then('the dialog {string} names {string}', (_ctx, title: string, name: string) => {
        const dialog = screen.getByRole('dialog', { name: title })
        expect(dialog).toBeVisible()
        expect(dialog).toHaveTextContent(name)
      })
      And('the table is not saved yet', () => {
        expect(backend.state.calls).toEqual([])
      })
      When('I click {string} in the dialog', clickInDialog)
      Then(
        'the table is saved with every type sent to {string}, after the consent to {string}',
        async (_ctx, id: string, consented: string) => {
          await waitFor(() => {
            expect(backend.state.calls).toEqual([
              ['consent', [consented]],
              ['setRoutes', [everyType(id)]],
            ])
          })
        },
      )
    },
  )

  Scenario('cancelling the question about the remote toolkit saves nothing', ({ Given, When, And, Then }) => {
    Given('the document analysis modules:', (_ctx, table: Record<string, string>[]) => {
      modulesOf(table)
    })
    When('I open the section "Documents"', openSection)
    And('I click {string}', click)
    And('I click {string} in the dialog', clickInDialog)
    Then('no dialog asks for a consent', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).toBeNull()
      })
    })
    And('the table is not saved yet', () => {
      expect(backend.state.calls).toEqual([])
    })
  })

  Scenario('a remote toolkit consented once is used with no question', ({ Given, When, And, Then }) => {
    Given('the document analysis modules:', (_ctx, table: Record<string, string>[]) => {
      modulesOf(table)
    })
    When('I open the section "Documents"', openSection)
    And('I click {string}', click)
    Then('no dialog asks for a consent', () => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    And('the table is saved with every type sent to {string}, with no consent recorded', savedWithNoConsent)
  })

  Scenario("the toolkit's module is shown under its translated name", ({ Given, When, Then }) => {
    Given('the document analysis modules:', (_ctx, table: Record<string, string>[]) => {
      modulesOf(table)
    })
    When('I open the section "Documents"', openSection)
    Then(
      'the module {string} is offered as {string} for the type {string}',
      (_ctx, id: string, name: string, type: string) => {
        const select = screen.getByRole('combobox', { name: `Add a module to ${type}` })
        expect(within(select).getByRole('option', { name })).toHaveValue(id)
      },
    )
  })
})
