import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { SettingsView } from './components/SettingsView'

// The schema of the email module's imap_smtp kind, as the backend sends it
// in ModuleView.accountKinds (internal/modules/email/module.go).
const imapSmtpSchema = {
  type: 'object',
  required: ['username', 'address', 'imap', 'smtp'],
  properties: {
    username: { type: 'string', minLength: 1 },
    password: { type: 'string', format: 'password' },
    address: { type: 'string', format: 'email' },
    imap: {
      type: 'object',
      required: ['host'],
      properties: {
        host: { type: 'string', minLength: 1 },
        port: { type: 'integer', minimum: 1, maximum: 65535, default: 993 },
        security: { type: 'string', enum: ['tls', 'starttls'], default: 'tls' },
      },
      additionalProperties: false,
    },
    smtp: {
      type: 'object',
      required: ['host'],
      properties: {
        host: { type: 'string', minLength: 1 },
        port: { type: 'integer', minimum: 1, maximum: 65535, default: 465 },
        security: { type: 'string', enum: ['tls', 'starttls'], default: 'tls' },
      },
      additionalProperties: false,
    },
  },
  additionalProperties: false,
}

// An account as wails.AccountView sends it: its configuration without the
// secrets, and which secrets the keychain holds.
const account = (id: string, address: string) => ({
  id,
  kind: 'imap_smtp',
  config: {
    username: address,
    address,
    imap: { host: 'imap.example.test', port: 993, security: 'tls' },
    smtp: { host: 'smtp.example.test', port: 465, security: 'tls' },
  },
  secrets: { '/password': true },
})

const backend = vi.hoisted(() => {
  const state = {
    modules: [] as unknown[],
    test: { checks: [] as unknown[] },
    // The account bindings' calls, by method. Vitest clears mock calls
    // before each test, and every step is a test: a When step's call is
    // kept here for its Then step.
    calls: { AddAccount: [], UpdateAccount: [], DeleteAccount: [], TestAccount: [] } as Record<
      'AddAccount' | 'UpdateAccount' | 'DeleteAccount' | 'TestAccount',
      unknown[][]
    >,
  }
  return {
    state,
    // The SettingsService binding: the account methods are E10-6's.
    settings: {
      Get: vi.fn(() =>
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
      ),
      Modules: vi.fn(() => Promise.resolve(state.modules)),
      SaveModuleConfig: vi.fn(() => Promise.resolve()),
      AddAccount: (...args: unknown[]) => {
        state.calls.AddAccount.push(args)
        return Promise.resolve()
      },
      UpdateAccount: (...args: unknown[]) => {
        state.calls.UpdateAccount.push(args)
        return Promise.resolve()
      },
      DeleteAccount: (...args: unknown[]) => {
        state.calls.DeleteAccount.push(args)
        return Promise.resolve()
      },
      TestAccount: (...args: unknown[]) => {
        state.calls.TestAccount.push(args)
        return Promise.resolve(state.test)
      },
    },
    models: { List: () => Promise.resolve([]) },
    preferences: { Language: () => new Promise(() => undefined), SetLanguage: () => Promise.resolve() },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)

const feature = await loadFeature('./AccountsSection.feature')

/** The accounts section of the Emails page. */
const accounts = (name = 'Accounts') => screen.getByRole('region', { name })

/** Where the account form is: its dialog if it opens in one, else the section. */
const form = () => screen.queryByRole('dialog') ?? accounts()

/** The row of an account in the list. */
const row = (id: string, section = accounts()) => {
  const found = within(section)
    .getAllByRole('listitem')
    .find((li) => within(li).queryByText(id, { exact: true }) !== null)
  if (found === undefined) {
    throw new Error(`no account row "${id}"`)
  }
  return found
}

/** A line of the connection test's result. */
const line = (label: string) => {
  const found = within(form())
    .getAllByRole('listitem')
    .find((li) => li.textContent.includes(label))
  if (found === undefined) {
    throw new Error(`no result line "${label}"`)
  }
  return found
}

/** The calls of an account binding, as the component made them. */
const calls = (method: keyof typeof backend.state.calls) => backend.state.calls[method]

/** The last call of an account binding. */
const lastCall = (method: keyof typeof backend.state.calls) => {
  const made = calls(method)
  if (made.length === 0) {
    throw new Error('not called')
  }
  return made[made.length - 1] ?? []
}

const openPage = async () => {
  renderInLocale(<SettingsView initialSection="modules" />, 'en')
  await waitFor(() => accounts())
}

const fillIn = async (id: string, username: string, password: string, host: string) => {
  await userEvent.click(within(accounts()).getByRole('button', { name: 'Add an account' }))
  const f = form()
  await userEvent.type(within(f).getByLabelText('Name'), id)
  await userEvent.type(within(f).getByLabelText('Username'), username)
  await userEvent.type(within(f).getByLabelText('Password'), password)
  await userEvent.type(within(f).getByLabelText('Email address'), username)
  await userEvent.type(within(within(f).getByRole('group', { name: 'IMAP' })).getByLabelText('Host'), host)
  await userEvent.type(within(within(f).getByRole('group', { name: 'SMTP' })).getByLabelText('Host'), host)
}

describeFeature(feature, ({ Background, Scenario, ScenarioOutline }) => {
  Background(({ Given }) => {
    Given(
      'the Emails module with the accounts {string} for {string} and {string} for {string}, both with a stored password',
      (_ctx, a: string, aAddress: string, b: string, bAddress: string) => {
        vi.clearAllMocks()
        backend.state.test = { checks: [] }
        backend.state.calls = { AddAccount: [], UpdateAccount: [], DeleteAccount: [], TestAccount: [] }
        backend.state.modules = [
          {
            id: 'email',
            version: '0.1.0',
            schema: { type: 'object', additionalProperties: false },
            config: {},
            enabled: true,
            accountKinds: { imap_smtp: { schema: imapSmtpSchema } },
            accounts: [account(a, aAddress), account(b, bAddress)],
          },
        ]
      },
    )
  })

  Scenario('an account is added from a form generated from the kind\'s schema', ({ When, And, Then }) => {
    When('I open the Emails page', openPage)
    And(
      'I add the account {string} with the username {string}, the password {string} and the IMAP and SMTP host {string}',
      async (_ctx, id: string, username: string, password: string, host: string) => {
        await fillIn(id, username, password, host)
        await userEvent.click(within(form()).getByRole('button', { name: 'Save' }))
      },
    )
    Then(
      'the account {string} of kind {string} is sent to the backend with the password {string}',
      async (_ctx, id: string, kind: string, password: string) => {
        await waitFor(() => {
          expect(calls('AddAccount')).toHaveLength(1)
        })
        const [module, sentId, sentKind, config] = lastCall('AddAccount')
        expect([module, sentId, sentKind]).toEqual(['email', id, kind])
        expect(config).toMatchObject({
          username: 'alice@perso.test',
          password,
          address: 'alice@perso.test',
          imap: { host: 'mail.perso.test' },
          smtp: { host: 'mail.perso.test' },
        })
      },
    )
    And('no kind picker was shown', () => {
      expect(within(form()).queryByRole('combobox', { name: 'Kind' })).toBeNull()
    })
  })

  Scenario(
    'an account is edited without changing its name or sending its password back',
    ({ When, And, Then }) => {
      When('I open the Emails page', openPage)
      And('I edit the account {string}', async (_ctx, id: string) => {
        await userEvent.click(within(row(id)).getByRole('button', { name: 'Edit' }))
      })
      Then('its name is read-only, with the help {string}', (_ctx, help: string) => {
        const name = within(form()).getByLabelText('Name')
        expect(name).toHaveValue('work')
        expect(name instanceof HTMLInputElement && (name.readOnly || name.disabled)).toBe(true)
        expect(name).toHaveAccessibleDescription(expect.stringContaining(help))
      })
      And('its password shows {string} with a {string} button', (_ctx, text: string, button: string) => {
        expect(within(form()).getByText(text)).toBeVisible()
        expect(within(form()).getByRole('button', { name: button })).toBeVisible()
      })
      When('I change its username to {string} and save', async (_ctx, username: string) => {
        const input = within(form()).getByLabelText('Username')
        await userEvent.clear(input)
        await userEvent.type(input, username)
        await userEvent.click(within(form()).getByRole('button', { name: 'Save' }))
      })
      Then(
        'the account {string} is updated with the username {string} and no password',
        async (_ctx, id: string, username: string) => {
          await waitFor(() => {
            expect(calls('UpdateAccount')).toHaveLength(1)
          })
          const [module, sentId, config] = lastCall('UpdateAccount')
          expect([module, sentId]).toEqual(['email', id])
          expect(config).toMatchObject({ username })
          expect((config as Record<string, unknown>)['password']).toBeUndefined()
        },
      )
    },
  )

  Scenario('removing an account asks for a confirmation that names it', ({ When, And, Then }) => {
    When('I open the Emails page', openPage)
    And('I remove the account {string}', async (_ctx, id: string) => {
      await userEvent.click(within(row(id)).getByRole('button', { name: 'Remove' }))
    })
    Then('a confirmation asks {string}', async (_ctx, question: string) => {
      expect(await screen.findByRole('alertdialog')).toHaveTextContent(question)
      expect(calls('DeleteAccount')).toHaveLength(0)
    })
    When('I confirm the removal', async () => {
      await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Remove' }))
    })
    Then('the account {string} is removed from the backend', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('DeleteAccount')).toContainEqual(['email', id])
      })
    })
  })

  ScenarioOutline('the account name is checked as it is typed', ({ When, And, Then }, variables) => {
    When('I open the Emails page', openPage)
    And('I start adding an account named "<name>"', async () => {
      await userEvent.click(within(accounts()).getByRole('button', { name: 'Add an account' }))
      await userEvent.type(within(form()).getByLabelText('Name'), String(variables['name']))
    })
    Then('the error "<error>" is shown under the name', async () => {
      const name = within(form()).getByLabelText('Name')
      await waitFor(() => {
        expect(name).toHaveAccessibleDescription(expect.stringContaining(String(variables['error'])))
      })
      expect(name).toHaveAttribute('aria-invalid', 'true')
    })
  })

  ScenarioOutline('a typed account name is converted into one the backend accepts', ({ When, And, Then }, variables) => {
    When('I open the Emails page', openPage)
    And('I start adding an account named "<typed>"', async () => {
      await userEvent.click(within(accounts()).getByRole('button', { name: 'Add an account' }))
      await userEvent.type(within(form()).getByLabelText('Name'), String(variables['typed']))
    })
    Then('the name reads "<name>"', () => {
      expect(within(form()).getByLabelText('Name')).toHaveValue(String(variables['name']))
    })
  })

  Scenario('the connection test shows one result per side and saves nothing', ({ Given, When, And, Then }) => {
    Given(
      "the backend's connection test answers the reading side succeeded and the sending side failed with {string}",
      (_ctx, code: string) => {
        backend.state.test = {
          checks: [
            { side: 'read', ok: true },
            { side: 'send', ok: false, error: { code, params: { account: 'perso' } } },
          ],
        }
      },
    )
    When('I open the Emails page', openPage)
    And(
      'I fill in the account {string} with the username {string}, the password {string} and the IMAP and SMTP host {string}',
      async (_ctx, id: string, username: string, password: string, host: string) => {
        await fillIn(id, username, password, host)
      },
    )
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(within(form()).getByRole('button', { name }))
    })
    Then('the connection of {string} is tested with the password {string}', async (_ctx, id: string, password: string) => {
      await waitFor(() => {
        expect(calls('TestAccount')).toHaveLength(1)
      })
      const [module, sentId, kind, config] = lastCall('TestAccount')
      expect([module, sentId, kind]).toEqual(['email', id, 'imap_smtp'])
      expect(config).toMatchObject({ password })
    })
    const says = async (_ctx: unknown, label: string, outcome: string) => {
      await waitFor(() => {
        expect(line(label)).toHaveTextContent(outcome)
      })
    }
    And('the line {string} says {string}', says)
    And('the line {string} shows the error {string}', says)
    And('no account was saved', () => {
      expect(calls('AddAccount')).toHaveLength(0)
      expect(calls('UpdateAccount')).toHaveLength(0)
    })
  })

  Scenario('the accounts are listed in French', ({ When, Then, And }) => {
    When('the Emails page is shown in {string}', async (_ctx, locale: string) => {
      if (!isLocale(locale)) {
        throw new Error(`unknown locale ${locale}`)
      }
      renderInLocale(<SettingsView initialSection="modules" />, locale)
      await waitFor(() => accounts('Comptes'))
    })
    Then(
      'the section {string} lists {string} with {string} and {string} with {string}',
      (_ctx, section: string, a: string, aAddress: string, b: string, bAddress: string) => {
        const s = accounts(section)
        expect(row(a, s)).toHaveTextContent(aAddress)
        expect(row(b, s)).toHaveTextContent(bAddress)
      },
    )
    And('it offers {string}', (_ctx, name: string) => {
      expect(within(accounts('Comptes')).getByRole('button', { name })).toBeVisible()
    })
  })
})
