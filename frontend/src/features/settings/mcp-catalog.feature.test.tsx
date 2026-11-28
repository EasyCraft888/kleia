import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

const backend = vi.hoisted(() => {
  const state = {
    presets: [] as unknown[],
    calls: [] as [string, unknown[]][],
    refusal: undefined as Error | undefined,
  }
  return {
    state,
    mcp: {
      List: () => Promise.resolve([]),
      Presets: () => Promise.resolve(state.presets),
      AddPreset: (...args: unknown[]) => {
        state.calls.push(['addPreset', args])
        return state.refusal === undefined ? Promise.resolve() : Promise.reject(state.refusal)
      },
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

const feature = await loadFeature('./mcp-catalog.feature')

const TOKEN = 'Integration token (Notion → Settings → Integrations)'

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
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('heading', { level: 3, name: 'Suggested servers' })
}

async function click(_ctx: unknown, name: string) {
  await userEvent.click(await screen.findByRole('button', { name }))
}

async function type(_ctx: unknown, value: string, label: string) {
  await userEvent.type(await screen.findByLabelText(label), value)
}

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given }) => {
    Given('the catalog:', (_ctx, rows: Record<string, string>[]) => {
      backend.state.calls = []
      backend.state.refusal = undefined
      backend.state.presets = rows.map((r) => {
        const http = r['transport'] === 'http'
        // "url" is the address of the instance, typed in clear; the others
        // are tokens, typed masked.
        const names = (r['input'] ?? '')
          .split(',')
          .map((n) => n.trim())
          .filter((n) => n !== '')
        const tokens = names.filter((n) => n !== 'url')
        const variables = tokens.map((name) => ({ name, value: '', secret: true }))
        return {
          id: r['id'],
          runtime: r['runtime'] === '' ? undefined : r['runtime'],
          runtimeMissing: r['runtime missing'] === 'yes',
          added: r['added'] === 'yes',
          remote: http,
          inputs: names.map((name) =>
            name === 'url'
              ? { kind: 'url', name, secret: false }
              : { kind: http ? 'header' : 'env', name, secret: true },
          ),
          draft: {
            id: r['id'],
            name: r['name'],
            transport: r['transport'],
            command: http ? '' : r['runtime'],
            args: http ? [] : ['-y', `${r['id'] ?? ''}-mcp@1.0.0`],
            env: http ? [] : variables,
            url: http && !names.includes('url') ? `https://${r['id'] ?? ''}.example/mcp` : '',
            headers: http ? variables : [],
            enabled: true,
          },
        }
      })
    })
  })

  Scenario('the catalog shows what each server needs', ({ When, Then, And }) => {
    When('I open the section {string}', openSection)
    Then('the suggested server {string} shows {string} and {string}', (_ctx, name: string, a: string, b: string) => {
      expect(within(suggested(name)).getByText(a)).toBeVisible()
      expect(within(suggested(name)).getByText(b)).toBeVisible()
      expect(suggested(name).querySelector('[data-brand="github"]')).not.toBeNull()
    })
    And('the button {string} is disabled', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    })
    And('the suggested server {string} shows {string}', (_ctx, name: string, text: string) => {
      expect(within(suggested(name)).getByText(text)).toBeVisible()
      // No brand: a generic icon of what it does.
      expect(suggested(name).querySelector('[data-icon="time"]')).not.toBeNull()
    })
  })

  Scenario('add a suggested server with its token', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    And('I type {string} in {string}', type)
    Then('the token field is masked', () => {
      expect(screen.getByLabelText(TOKEN)).toHaveAttribute('type', 'password')
    })
    When('I click {string}', click)
    Then(
      'the preset {string} is added with {string} set to {string}',
      async (_ctx, id: string, name: string, value: string) => {
        await waitFor(() => {
          expect(backend.state.calls).toEqual([['addPreset', [id, { [name]: value }]]])
        })
      },
    )
    And('the dialog closes', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).toBeNull()
      })
    })
  })

  Scenario('a refused suggested server shows its error in the dialog', ({ Given, When, And, Then }) => {
    Given('the backend refuses the preset with {string}', (_ctx, code: string) => {
      backend.state.refusal = new Error(code, { cause: { code, params: { id: 'notion_local' } } })
    })
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    And('I type {string} in {string}', type)
    And('I confirm with {string}', click)
    Then('the dialog shows {string}', async (_ctx, text: string) => {
      expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent(text)
    })
  })

  Scenario('a custom setup starts from the suggested server', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    And('I choose {string}', click)
    Then(
      'the form {string} is filled with the identifier {string} and the command {string}',
      async (_ctx, name: string, id: string, command: string) => {
        const form = await screen.findByRole('form', { name })
        expect(within(form).getByRole('textbox', { name: 'Identifier' })).toHaveValue(id)
        expect(within(form).getByRole('textbox', { name: 'Command' })).toHaveValue(command)
        expect(within(form).getByLabelText('Value')).toHaveAttribute('type', 'password')
      },
    )
  })

  Scenario('n8n with a token asks for the address of the instance and its token', ({ When, And, Then }) => {
    When('I open the section {string}', openSection)
    And('I click {string}', click)
    Then('the field {string} is in clear', async (_ctx, label: string) => {
      expect(await screen.findByLabelText(label)).toHaveAttribute('type', 'text')
    })
    And('the field {string} is masked', (_ctx, label: string) => {
      expect(screen.getByLabelText(label)).toHaveAttribute('type', 'password')
    })
    And('the button {string} is disabled', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeDisabled()
    })
    When('I type {string} in {string}', type)
    And('I type {string} in {string}', type)
    And('I confirm with {string}', click)
    Then(
      'the preset {string} is added with {string} set to {string} and {string} set to {string}',
      async (_ctx, id: string, a: string, va: string, b: string, vb: string) => {
        await waitFor(() => {
          expect(backend.state.calls).toEqual([['addPreset', [id, { [a]: va, [b]: vb }]]])
        })
        expect(suggested('n8n (token)').querySelector('[data-brand="n8n"]')).not.toBeNull()
      },
    )
  })
})
