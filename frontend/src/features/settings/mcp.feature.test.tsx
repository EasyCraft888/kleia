import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

const backend = vi.hoisted(() => {
  const state = {
    servers: [] as unknown[],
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
    mcp: {
      List: () => Promise.resolve(state.servers),
      Presets: () => Promise.resolve([]),
      Add: record('add'),
      SetEnabled: record('setEnabled'),
      Remove: record('remove'),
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

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/mcpservice', () => backend.mcp)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./mcp.feature')

const REMOTE = 'Remote server: the arguments of every call and the data they contain leave your computer.'

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

const card = (name: string) => screen.getByRole('region', { name })

async function openSection(_ctx: unknown, name: string) {
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
}

async function openForm() {
  await openSection(undefined, 'MCP servers')
  await userEvent.click(screen.getByRole('button', { name: 'Add a server' }))
  return screen.getByRole('form', { name: 'Add an MCP server' })
}

function last(elements: HTMLElement[]): HTMLElement {
  const el = elements.at(-1)
  if (el === undefined) {
    throw new Error('no element')
  }
  return el
}

async function addVariable(form: HTMLElement, button: string, name: string, value: string) {
  await userEvent.click(within(form).getByRole('button', { name: button }))
  const names = within(form).getAllByRole('textbox', { name: 'Name' })
  await userEvent.type(last(names), name)
  const secrets = within(form).getAllByRole('checkbox', { name: 'Secret' })
  await userEvent.click(last(secrets))
  const values = within(form).getAllByLabelText('Value')
  await userEvent.type(last(values), value)
}

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given }) => {
    Given('the MCP servers:', (_ctx, rows: Record<string, string>[]) => {
      backend.state.calls = []
      backend.state.servers = rows.map((r) => {
        const id = r['id'] ?? ''
        return {
          id: r['id'],
          name: r['name'],
          transport: r['transport'],
          command: r['transport'] === 'stdio' ? `${id}-mcp` : '',
          args: [],
          env: [],
          url: r['transport'] === 'http' ? `https://${id}.example/mcp` : '',
          headers: [],
          enabled: true,
          remote: r['transport'] === 'http',
          state: r['state'],
          error: r['error'] === '' ? undefined : { code: r['error'], params: { id: r['id'] } },
          tools: r['tool'] === '' ? [] : [{ server: 'search-issues', name: r['tool'], description: 'Search' }],
        }
      })
    })
  })

  Scenario('the servers are listed with their status, their error and their tools', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then(
      'the server {string} shows {string} and its tools folded under {string}',
      async (_ctx, name: string, state: string, button: string) => {
        const c = await waitFor(() => card(name))
        expect(within(c).getByText(state)).toBeVisible()
        expect(within(c).getByRole('button', { name: button })).toHaveAttribute('aria-expanded', 'false')
        expect(within(c).queryByText('github.search_issues')).toBeNull()
      },
    )
    When('I unfold {string} of {string}', async (_ctx, button: string, name: string) => {
      await userEvent.click(within(card(name)).getByRole('button', { name: button }))
    })
    Then('the server {string} shows the tool {string}', (_ctx, name: string, tool: string) => {
      expect(within(card(name)).getByText(tool)).toBeVisible()
    })
    When('I fold {string} of {string}', async (_ctx, button: string, name: string) => {
      await userEvent.click(within(card(name)).getByRole('button', { name: button }))
    })
    Then('the server {string} hides the tool {string}', async (_ctx, name: string, tool: string) => {
      await waitFor(() => {
        expect(within(card(name)).queryByText(tool)).toBeNull()
      })
    })
    And('the server {string} shows {string} and {string}', (_ctx, name: string, state: string, error: string) => {
      expect(within(card(name)).getByText(state)).toBeVisible()
      expect(within(card(name)).getByRole('alert')).toHaveTextContent(error)
    })
  })

  Scenario('a remote server warns that data leaves the computer', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then('the server {string} shows {string}', async (_ctx, name: string, text: string) => {
      const c = await waitFor(() => card(name))
      expect(within(c).getByText(text)).toBeVisible()
    })
    And('the server {string} does not warn that data leaves the computer', (_ctx, name: string) => {
      expect(within(card(name)).queryByText(REMOTE)).toBeNull()
    })
  })

  Scenario('the form of a remote server warns and masks a secret header', ({ When, Then, And }) => {
    When(
      'I fill the form of the remote server {string} at {string} with the secret header {string} set to {string}',
      async (_ctx, id: string, url: string, header: string, value: string) => {
        const form = await openForm()
        await userEvent.type(within(form).getByRole('textbox', { name: 'Identifier' }), id)
        await userEvent.click(within(form).getByRole('radio', { name: 'Remote server' }))
        await userEvent.type(within(form).getByRole('textbox', { name: 'Address' }), url)
        await addVariable(form, 'Add a header', header, value)
      },
    )
    Then('the form shows {string}', (_ctx, text: string) => {
      expect(within(screen.getByRole('form', { name: 'Add an MCP server' })).getByText(text)).toBeVisible()
    })
    And('the value of the header {string} is masked', () => {
      const form = screen.getByRole('form', { name: 'Add an MCP server' })
      expect(within(form).getByLabelText('Value')).toHaveAttribute('type', 'password')
    })
    When('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then(
      'the server {string} is added over {string} at {string} with the secret header {string} set to {string}',
      async (_ctx, id: string, transport: string, url: string, header: string, value: string) => {
        await waitFor(() => {
          expect(calls('add')).toEqual([
            [
              {
                id,
                name: '',
                transport,
                command: '',
                args: [],
                env: [],
                url,
                headers: [{ name: header, value, secret: true }],
                auth: '',
                oauthClientId: '',
                oauthClientSecret: '',
                enabled: true,
              },
            ],
          ])
        })
      },
    )
  })

  Scenario('add a local server with its arguments and a secret variable', ({ When, Then }) => {
    When(
      'I add the local server {string} running {string} with the arguments {string} and {string} and the secret variable {string} set to {string}',
      async (_ctx, id: string, command: string, a1: string, a2: string, name: string, value: string) => {
        const form = await openForm()
        await userEvent.type(within(form).getByRole('textbox', { name: 'Identifier' }), id)
        await userEvent.type(within(form).getByRole('textbox', { name: 'Command' }), command)
        await userEvent.type(within(form).getByRole('textbox', { name: 'Arguments' }), `${a1}{Enter}${a2}`)
        await addVariable(form, 'Add a variable', name, value)
        await userEvent.click(within(form).getByRole('button', { name: 'Add the server' }))
      },
    )
    Then(
      'the server {string} is added over {string} running {string} with the arguments {string} and the secret variable {string} set to {string}',
      async (_ctx, id: string, transport: string, command: string, args: string, name: string, value: string) => {
        await waitFor(() => {
          expect(calls('add')).toEqual([
            [
              {
                id,
                name: '',
                transport,
                command,
                args: args.split(', '),
                env: [{ name, value, secret: true }],
                url: '',
                headers: [],
                auth: '',
                oauthClientId: '',
                oauthClientSecret: '',
                enabled: true,
              },
            ],
          ])
        })
      },
    )
  })

  Scenario('disable a server', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I turn off {string}', async (_ctx, name: string) => {
      await userEvent.click(await screen.findByRole('switch', { name }))
    })
    Then('the server {string} is saved disabled', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('setEnabled')).toEqual([[id, false]])
      })
    })
  })

  Scenario('remove a server after a confirmation', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(await screen.findByRole('button', { name }))
    })
    Then('the dialog {string} asks for a confirmation', async (_ctx, title: string) => {
      expect(await screen.findByRole('dialog', { name: title })).toBeVisible()
      expect(calls('remove')).toEqual([])
    })
    When('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }))
    })
    Then('the server {string} is removed', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('remove')).toEqual([[id]])
      })
    })
  })
})
