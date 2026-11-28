import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

const backend = vi.hoisted(() => {
  const state = {
    servers: [] as unknown[],
    calls: [] as [string, unknown[]][],
    /** Ends the sign-in in progress: consents (no error) or refuses. */
    finish: undefined as ((error?: unknown) => void) | undefined,
    refusal: undefined as unknown,
  }
  /** A refusal as Wails rejects it: an Error carrying the payload. */
  const refusal = (payload: unknown) => new Error('refused', { cause: JSON.stringify(payload) })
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
      OAuthRedirect: () => Promise.resolve('http://127.0.0.1:53134'),
      SignIn: (...args: unknown[]) => {
        state.calls.push(['signIn', args])
        if (state.refusal !== undefined) {
          return Promise.reject(refusal(state.refusal))
        }
        return new Promise<void>((resolve, reject) => {
          state.finish = (error?: unknown) => {
            if (error === undefined) {
              resolve()
            } else {
              reject(refusal(error))
            }
          }
        })
      },
      CancelSignIn: (...args: unknown[]) => {
        state.calls.push(['cancelSignIn', args])
        state.finish?.({ code: 'mcp.sign_in_cancelled', params: { id: args[0] } })
        return Promise.resolve()
      },
      SignOut: record('signOut'),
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

const feature = await loadFeature('./mcp-oauth.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

const card = (name: string) => screen.getByRole('region', { name })

const form = () => screen.getByRole('form', { name: 'Add an MCP server' })

async function openSection(_ctx: unknown, name: string) {
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
}

async function fillOAuth(_ctx: unknown, id: string, url: string) {
  await openSection(undefined, 'MCP servers')
  await userEvent.click(screen.getByRole('button', { name: 'Add a server' }))
  const f = form()
  await userEvent.type(within(f).getByRole('textbox', { name: 'Identifier' }), id)
  await userEvent.click(within(f).getByRole('radio', { name: 'Remote server' }))
  await userEvent.type(within(f).getByRole('textbox', { name: 'Address' }), url)
  await userEvent.click(within(f).getByRole('radio', { name: 'OAuth sign-in' }))
}

async function click(_ctx: unknown, name: string) {
  await userEvent.click(await screen.findByRole('button', { name }))
}

function addedWith(_ctx: unknown, id: string, client: string, secret: string) {
  return waitFor(() => {
    const [draft] = calls('add')[0] ?? []
    expect(draft).toMatchObject({
      id,
      transport: 'http',
      auth: 'oauth',
      oauthClientId: client,
      oauthClientSecret: secret,
    })
  })
}

function signInStarts(_ctx: unknown, id: string) {
  return waitFor(() => {
    expect(calls('signIn')).toEqual([[id]])
  })
}

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given }) => {
    Given('the MCP servers:', (_ctx, rows: Record<string, string>[]) => {
      backend.state.calls = []
      backend.state.finish = undefined
      backend.state.refusal = undefined
      backend.state.servers = rows.map((r) => ({
        id: r['id'],
        name: r['name'],
        transport: 'http',
        command: '',
        args: [],
        env: [],
        url: `https://${r['id'] ?? ''}.example/mcp`,
        headers: [],
        auth: 'oauth',
        oauthClientId: '',
        oauthClientSecret: '',
        enabled: true,
        remote: true,
        state: r['state'],
        error: r['error'] === '' ? undefined : { code: r['error'], params: { id: r['id'] } },
        tools: [],
        signedIn: r['signed in'] === 'yes',
      }))
    })
  })

  Scenario('add a remote server that signs in with OAuth', ({ When, Then, And }) => {
    When('I fill the form of the remote server {string} at {string} with the OAuth sign-in', fillOAuth)
    Then('the form shows {string} and no client secret', (_ctx, label: string) => {
      expect(within(form()).getByRole('textbox', { name: label })).toBeVisible()
      expect(within(form()).queryByLabelText('Client secret')).toBeNull()
    })
    When('I click {string}', click)
    Then('the server {string} is added with OAuth and the client {string} and the secret {string}', addedWith)
    And('the sign-in of {string} starts', signInStarts)
  })

  Scenario("add a remote server with the user's own OAuth client", ({ When, And, Then }) => {
    When('I fill the form of the remote server {string} at {string} with the OAuth sign-in', fillOAuth)
    And('I type the client ID {string} and the client secret {string}', async (_ctx, id: string, secret: string) => {
      await userEvent.type(within(form()).getByRole('textbox', { name: 'Client ID (optional)' }), id)
      await userEvent.type(within(form()).getByLabelText('Client secret'), secret)
    })
    Then('the client secret is masked', () => {
      expect(within(form()).getByLabelText('Client secret')).toHaveAttribute('type', 'password')
    })
    And('the form shows {string}', async (_ctx, text: string) => {
      expect(await within(form()).findByText(text)).toBeVisible()
    })
    When('I click {string}', click)
    Then('the server {string} is added with OAuth and the client {string} and the secret {string}', addedWith)
  })

  Scenario('a server waiting for a sign-in is signed in from its card', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then(
      'the server {string} shows {string} and {string}',
      async (_ctx, name: string, state: string, error: string) => {
        const c = await waitFor(() => card(name))
        expect(within(c).getByText(state)).toBeVisible()
        expect(within(c).getByRole('alert')).toHaveTextContent(error)
      },
    )
    When('I click {string}', click)
    Then('the server {string} shows {string}', async (_ctx, name: string, text: string) => {
      expect(await within(card(name)).findByText(text)).toBeVisible()
    })
    And('the sign-in of {string} starts', signInStarts)
    When('the user consents in the browser', () => {
      backend.state.finish?.()
    })
    Then('the server {string} no longer shows {string}', async (_ctx, name: string, text: string) => {
      await waitFor(() => {
        expect(within(card(name)).queryByText(text)).toBeNull()
      })
    })
  })

  Scenario('the user cancels a sign-in in progress', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    And('I cancel the sign-in', async () => {
      await click(undefined, 'Cancel the sign-in')
    })
    Then('the sign-in of {string} is cancelled', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('cancelSignIn')).toEqual([[id]])
      })
      await waitFor(() => {
        expect(screen.queryByText('Finish signing in in your browser…')).toBeNull()
      })
    })
    And('no error is shown', () => {
      expect(screen.queryByText('The sign-in to “notion” was cancelled.')).toBeNull()
    })
  })

  Scenario('a refused sign-in is explained', ({ Given, When, And, Then }) => {
    Given('the sign-in will be refused with {string}', (_ctx, code: string) => {
      backend.state.refusal = { code, params: { id: 'notion' } }
    })
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    Then('the section shows {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
  })

  Scenario('sign out of a signed-in server', ({ When, Then }) => {
    When('I open the section {string}', openSection)
    Then('the server {string} shows {string}', async (_ctx, name: string, text: string) => {
      const c = await waitFor(() => card(name))
      expect(within(c).getByText(text)).toBeVisible()
    })
    When('I click {string}', click)
    Then('the server {string} is signed out', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('signOut')).toEqual([[id]])
      })
    })
  })
})
