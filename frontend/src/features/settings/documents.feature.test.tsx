import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// The Documents section over a fake DocumentsService (E38-9): View returns
// the types with the ids of their modules, in order, and the modules with
// their state, remote flag and consent; SetRoutes and Reset are recorded.

interface ModuleView {
  id: string
  remote: boolean
  state: string
  consented: boolean
}

type Table = Record<string, string[]>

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

const feature = await loadFeature('./documents.feature')

const STATES: Record<string, string> = {
  ready: 'ready',
  'not configured': 'not_configured',
  'needs an account': 'needs_account',
}

/** The name a module is shown by: its locale name, or its id when it has none (none of these scenarios' modules has one). */
const LABELS: Record<string, string> = {}
const label = (id: string) => LABELS[id] ?? id

/** A button name of the scenarios, its module id replaced by the module's name. */
const named = (button: string) => button.replace(/\S+$/, (id) => label(id))

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

const list = (value: string) =>
  value
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s !== '')

async function openSection() {
  const name = 'Documents'
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('list', { name: 'PDF' })
}

/** The ordered list of the modules of a type, named after the type. */
const typeList = (type: string) => screen.getByRole('list', { name: type })

const moduleItem = (type: string, id: string) => {
  const item = within(typeList(type))
    .getAllByRole('listitem')
    .find((li) => within(li).queryByText(label(id)) !== null)
  if (item === undefined) {
    throw new Error(`no module ${id} in the type ${type}`)
  }
  return item
}

const listsInOrder = (type: string, ids: string[]) => {
  const items = within(typeList(type)).queryAllByRole('listitem')
  expect(items).toHaveLength(ids.length)
  items.forEach((item, i) => {
    expect(within(item).getByText(label(ids[i] ?? ''))).toBeVisible()
  })
}

/** The table saved: the routing table of the Background with one type changed. */
const savedWith = async (type: string, modules: string) => {
  const want: Table = { ...backend.state.routes, [type]: list(modules) }
  await waitFor(() => {
    expect(calls('setRoutes')).toEqual([[want]])
  })
}

describeFeature(feature, ({ Background, Scenario, ScenarioOutline, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
  })

  Background(({ Given, And }) => {
    Given('the document analysis modules:', (_ctx, table: Record<string, string>[]) => {
      backend.state.modules = table.map((r) => ({
        id: r['module'] ?? '',
        remote: r['where'] === 'remote',
        state: STATES[r['state'] ?? ''] ?? '',
        consented: r['consented'] === 'yes',
      }))
    })
    And('the routing table:', (_ctx, table: Record<string, string>[]) => {
      backend.state.routes = Object.fromEntries(table.map((r) => [r['type'] ?? '', list(r['modules'] ?? '')]))
    })
  })

  Scenario(
    'each type is listed under its translated name, with its modules in order and their states',
    ({ When, Then, And }) => {
      When('I open the section "Documents"', openSection)
      Then('the type "PDF" lists "docling" then "cloud_ocr"', () => {
        listsInOrder('PDF', ['docling', 'cloud_ocr'])
      })
      And('the type "Images" lists "vision"', () => {
        listsInOrder('Images', ['vision'])
      })
      And('the type "Office" lists "docling"', () => {
        listsInOrder('Office', ['docling'])
      })
      And('the type "Other" lists "hosted"', () => {
        listsInOrder('Other', ['hosted'])
      })
      And('the module "cloud_ocr" of the type "PDF" shows "Ready"', () => {
        expect(within(moduleItem('PDF', 'cloud_ocr')).getByText('Ready')).toBeVisible()
      })
      And('the module "vision" of the type "Images" shows "Not configured"', () => {
        expect(within(moduleItem('Images', 'vision')).getByText('Not configured')).toBeVisible()
      })
      And('the module "hosted" of the type "Other" shows "Needs an account"', () => {
        expect(within(moduleItem('Other', 'hosted')).getByText('Needs an account')).toBeVisible()
      })
      And('the section offers no "Use the Kleia toolkit", no module "kleia_toolkit" being registered', () => {
        expect(backend.state.modules.some((m) => m.id === 'kleia_toolkit')).toBe(false)
        expect(screen.queryByRole('button', { name: 'Use the Kleia toolkit' })).toBeNull()
      })
    },
  )

  ScenarioOutline(
    '"<button>" in the PDF list saves the table with PDF documents sent to <saved>',
    ({ When, And, Then }, variables) => {
      When('I open the section "Documents"', openSection)
      And('I click "<button>" in the type "PDF"', async () => {
        const pdf = screen.getByRole('list', { name: 'PDF' })
        await userEvent.click(within(pdf).getByRole('button', { name: named(String(variables['button'])) }))
      })
      Then('the table is saved with pdf sent to "<saved>"', () => savedWith('pdf', String(variables['saved'])))
    },
  )

  const addModule = async (_ctx: unknown, id: string, type: string) => {
    await userEvent.selectOptions(screen.getByRole('combobox', { name: `Add a module to ${type}` }), id)
    await userEvent.click(screen.getByRole('button', { name: `Add to ${type}` }))
  }

  Scenario(
    'adding a remote module never consented to says the documents leave the computer before saving',
    ({ When, And, Then }) => {
      When('I open the section "Documents"', openSection)
      And('I add the module {string} to the type {string}', addModule)
      Then('the dialog {string} names {string}', (_ctx, title: string, id: string) => {
        const dialog = screen.getByRole('dialog', { name: title })
        expect(dialog).toBeVisible()
        expect(dialog).toHaveTextContent(id)
      })
      And('the table is not saved yet', () => {
        expect(calls('setRoutes')).toEqual([])
      })
      When('I click {string}', async (_ctx, name: string) => {
        await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }))
      })
      Then('the table is saved with office sent to {string}', async (_ctx, modules: string) => {
        await savedWith('office', modules)
        // The consent comes from the dialog, recorded before the table is saved.
        expect(backend.state.calls.map(([n, args]) => [n, n === 'consent' ? args : []])).toEqual([
          ['consent', ['vision']],
          ['setRoutes', []],
        ])
      })
    },
  )

  Scenario('a remote module consented once is added without asking again', ({ When, And, Then }) => {
    When('I open the section "Documents"', openSection)
    And('I add the module {string} to the type {string}', addModule)
    Then('no dialog asks for a consent', () => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    And('the table is saved with office sent to {string}', async (_ctx, modules: string) => {
      await savedWith('office', modules)
      expect(calls('consent')).toEqual([])
    })
  })

  Scenario('reset to defaults asks the backend to restore the default table', ({ When, And, Then }) => {
    When('I open the section "Documents"', openSection)
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the table is reset', async () => {
      await waitFor(() => {
        expect(calls('reset')).toEqual([[]])
      })
    })
  })

  Scenario(
    'the consent to a remote module says the documents of the indexed folders are sent too',
    ({ When, And, Then }) => {
      When('I open the section "Documents"', openSection)
      And('I add the module {string} to the type {string}', addModule)
      Then(
        'the dialog "Documents leave this computer" says the documents of the indexed folders are sent too',
        () => {
          const dialog = screen.getByRole('dialog', { name: 'Documents leave this computer' })
          expect(dialog).toHaveTextContent(/indexed folders/)
        },
      )
    },
  )
})
