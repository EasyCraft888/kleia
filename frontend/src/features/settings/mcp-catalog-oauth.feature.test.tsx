import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

const backend = vi.hoisted(() => {
  const state = {
    presets: [] as unknown[],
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
      List: () => Promise.resolve([]),
      Presets: () => Promise.resolve(state.presets),
      AddPreset: record('addPreset'),
      SignIn: record('signIn'),
      Add: () => Promise.resolve(),
      SetEnabled: () => Promise.resolve(),
      Remove: () => Promise.resolve(),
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

const feature = await loadFeature('./mcp-catalog-oauth.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

const suggested = (name: string) => {
  const item = screen.getByText(name, { selector: 'span' }).closest('li')
  if (item === null) {
    throw new Error(`no suggested server ${name}`)
  }
  return item
}

async function openSection(_ctx: unknown, name: string) {
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 3, name: 'Suggested servers' })
}

async function click(_ctx: unknown, name: string) {
  await userEvent.click(await screen.findByRole('button', { name }))
}

async function dialogShows(_ctx: unknown, text: string) {
  expect(await within(await screen.findByRole('dialog')).findByText(text)).toBeVisible()
}

function signInStarts(_ctx: unknown, id: string) {
  return waitFor(() => {
    expect(calls('signIn')).toEqual([[id]])
  })
}

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given }) => {
    Given('the OAuth presets:', (_ctx, rows: Record<string, string>[]) => {
      backend.state.calls = []
      backend.state.presets = rows.map((r) => {
        const own = r['needs client'] === 'yes'
        const typed = r['typed address'] === 'yes'
        return {
          id: r['id'],
          runtimeMissing: false,
          added: false,
          remote: true,
          oauth: true,
          needsClient: own,
          redirect: own ? 'http://127.0.0.1:53134' : undefined,
          inputs: own
            ? [
                { kind: 'oauth_client', name: 'clientId', secret: false },
                { kind: 'oauth_client', name: 'clientSecret', secret: true },
              ]
            : typed
              ? [{ kind: 'url', name: 'url', secret: false }]
              : [],
          draft: {
            id: r['id'],
            name: r['name'],
            transport: 'http',
            command: '',
            args: [],
            env: [],
            url: typed ? '' : `https://${r['id'] ?? ''}.example/mcp`,
            headers: [],
            auth: 'oauth',
            oauthClientId: '',
            oauthClientSecret: '',
            enabled: true,
          },
        }
      })
    })
  })

  Scenario('the catalog marks the servers that sign in', ({ When, Then }) => {
    When('I open the section {string}', openSection)
    Then('the suggested server {string} shows {string}', async (_ctx, name: string, text: string) => {
      await waitFor(() => {
        expect(within(suggested(name)).getByText(text)).toBeVisible()
      })
      expect(suggested(name).querySelector('[data-brand="linear"]')).not.toBeNull()
    })
  })

  Scenario('adding an OAuth server signs in to it', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    Then('the dialog shows {string}', dialogShows)
    When('I click {string}', click)
    Then('the preset {string} is added with nothing', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('addPreset')).toEqual([[id, {}]])
      })
    })
    And('the sign-in of {string} starts', signInStarts)
  })

  Scenario("a server that needs the user's own app", ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    Then('the dialog shows {string}', dialogShows)
    And('the button {string} is disabled', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    })
    When(
      'I type {string} in {string} and {string} in {string}',
      async (_ctx, id: string, idLabel: string, secret: string, secretLabel: string) => {
        await userEvent.type(screen.getByLabelText(idLabel), id)
        await userEvent.type(screen.getByLabelText(secretLabel), secret)
      },
    )
    Then('the field {string} is masked', (_ctx, label: string) => {
      expect(screen.getByLabelText(label)).toHaveAttribute('type', 'password')
    })
    When('I click {string}', click)
    Then(
      'the preset {string} is added with the client {string} and the secret {string}',
      async (_ctx, id: string, client: string, secret: string) => {
        await waitFor(() => {
          expect(calls('addPreset')).toEqual([[id, { clientId: client, clientSecret: secret }]])
        })
      },
    )
    And('the sign-in of {string} starts', signInStarts)
  })

  Scenario('a server the user hosts asks for its address, then signs in', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    Then('the field {string} is in clear', async (_ctx, label: string) => {
      expect(await screen.findByLabelText(label)).toHaveAttribute('type', 'text')
    })
    And('the button {string} is disabled', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    })
    When('I type {string} in {string}', async (_ctx, value: string, label: string) => {
      await userEvent.type(screen.getByLabelText(label), value)
    })
    And('I confirm with {string}', click)
    Then(
      'the preset {string} is added with {string} set to {string}',
      async (_ctx, id: string, name: string, value: string) => {
        await waitFor(() => {
          expect(calls('addPreset')).toEqual([[id, { [name]: value }]])
        })
        expect(suggested('n8n').querySelector('[data-brand="n8n"]')).not.toBeNull()
      },
    )
    And('the sign-in of {string} starts', signInStarts)
  })
})
