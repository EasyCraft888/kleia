import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { i18n, isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { SettingsView } from './components/SettingsView'

// The schema of the email module's imap_smtp kind, short: the form only
// needs it to offer the kind (internal/modules/email/module.go).
const imapSmtpSchema = {
  type: 'object',
  required: ['username', 'address', 'imap', 'smtp'],
  properties: {
    username: { type: 'string', minLength: 1 },
    password: { type: 'string', format: 'password' },
    address: { type: 'string', format: 'email' },
    imap: { type: 'object', required: ['host'], properties: { host: { type: 'string', minLength: 1 } } },
    smtp: { type: 'object', required: ['host'], properties: { host: { type: 'string', minLength: 1 } } },
  },
  additionalProperties: false,
}

// The gmail kind as the backend sends it in ModuleView.accountKinds (E10-7
// framing): the address is filled by the connect step, the refresh token is
// a hidden secret.
const gmailKind = {
  schema: {
    type: 'object',
    required: ['clientId', 'address'],
    properties: {
      clientId: { type: 'string', minLength: 1, maxLength: 256 },
      clientsecret: { type: 'string', format: 'password' },
      refreshtoken: { type: 'string', format: 'password' },
      address: { type: 'string', format: 'email' },
    },
    additionalProperties: false,
  },
  uiSchema: {
    'ui:order': ['clientId', 'clientsecret', 'address', 'refreshtoken'],
    address: { 'ui:widget': 'connect' },
    refreshtoken: { 'ui:widget': 'hidden' },
  },
}

// The outlook kind as the backend sends it (E10-8 framing): a public
// client, so no client secret; the tenant defaults to "common".
const outlookKind = {
  schema: {
    type: 'object',
    required: ['clientId', 'address'],
    properties: {
      clientId: { type: 'string', minLength: 1, maxLength: 64 },
      tenant: { type: 'string', pattern: '^[A-Za-z0-9.-]{1,64}$', default: 'common' },
      refreshtoken: { type: 'string', format: 'password' },
      address: { type: 'string', format: 'email' },
    },
    additionalProperties: false,
  },
  uiSchema: {
    address: { 'ui:widget': 'connect' },
    refreshtoken: { 'ui:widget': 'hidden' },
  },
}

type Method = 'AddAccount' | 'UpdateAccount' | 'ConnectAccount' | 'DiscardConnection'

const backend = vi.hoisted(() => {
  const state = {
    modules: [] as unknown[],
    // What ConnectAccount answers: the address Google reports, or a code.
    connect: { address: '', refusal: '' },
    // The bindings' calls, by method. Vitest clears mock calls before each
    // test, and every step is a test: a When step's call is kept here for
    // its Then step.
    calls: { AddAccount: [], UpdateAccount: [], ConnectAccount: [], DiscardConnection: [] } as Record<
      'AddAccount' | 'UpdateAccount' | 'ConnectAccount' | 'DiscardConnection',
      unknown[][]
    >,
  }
  /** A binding call as Wails returns it: a promise that can be cancelled. */
  const cancellable = <T,>(promise: Promise<T>) => Object.assign(promise, { cancel: () => undefined })
  const recorded =
    (method: 'AddAccount' | 'UpdateAccount' | 'DiscardConnection') =>
    (...args: unknown[]) => {
      state.calls[method].push(args)
      return cancellable(Promise.resolve())
    }
  return {
    state,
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
      AddAccount: recorded('AddAccount'),
      UpdateAccount: recorded('UpdateAccount'),
      DeleteAccount: () => Promise.resolve(),
      TestAccount: () => Promise.resolve({ checks: [] }),
      // SettingsService.ConnectAccount(module, id, kind, config): the
      // connection view, with the identities Google reports (E10-7).
      ConnectAccount: (...args: unknown[]) => {
        state.calls.ConnectAccount.push(args)
        const { address, refusal } = state.connect
        if (refusal !== '') {
          return cancellable(
            Promise.reject(new Error(refusal, { cause: { code: refusal, params: { account: String(args[1]) } } })),
          )
        }
        return cancellable(Promise.resolve({ identities: [{ address, config: { address } }] }))
      },
      DiscardConnection: recorded('DiscardConnection'),
    },
    models: { List: () => Promise.resolve([]) },
    preferences: { Language: () => new Promise(() => undefined), SetLanguage: () => Promise.resolve() },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)

const feature = await loadFeature('./ConnectWidget.feature')

/** The accounts section of the Emails page. */
const accounts = (name = 'Accounts') => screen.getByRole('region', { name })

/** The account form's dialog. */
const form = () => screen.getByRole('dialog')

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

const calls = (method: Method) => backend.state.calls[method]

const lastCall = (method: Method) => {
  const made = calls(method)
  if (made.length === 0) {
    throw new Error(`${method} was not called`)
  }
  return made[made.length - 1] ?? []
}

const button = (name: string) => within(form()).getByRole('button', { name })

const openPage = async () => {
  renderInLocale(<SettingsView initialSection="modules" />, 'en')
  await waitFor(() => accounts())
}

const startAdding = async (kind: string, id: string, clientId: string, secret: string) => {
  await userEvent.click(within(accounts()).getByRole('button', { name: 'Add an account' }))
  const picker = within(form()).getByRole('combobox', { name: 'Kind' })
  picker.focus()
  await userEvent.keyboard('{Enter}')
  await userEvent.click(await screen.findByRole('option', { name: kind }))
  await userEvent.type(within(form()).getByLabelText('Name'), id)
  await userEvent.type(within(form()).getByLabelText('Client ID'), clientId)
  await userEvent.type(within(form()).getByLabelText('Client secret'), secret)
}

const click = async (_ctx: unknown, name: string) => {
  await userEvent.click(button(name))
}

const shows = async (_ctx: unknown, text: string) => {
  expect(await within(form()).findByText(text)).toBeVisible()
}

const isDisabled = (_ctx: unknown, name: string) => {
  expect(button(name)).toBeDisabled()
}

const isEnabled = async (_ctx: unknown, name: string) => {
  await waitFor(() => {
    expect(button(name)).toBeEnabled()
  })
}

const noAddressTyped = () => {
  expect(within(form()).queryByRole('textbox', { name: /address/i })).toBeNull()
}

const discarded = async (_ctx: unknown, id: string) => {
  await waitFor(() => {
    expect(calls('DiscardConnection')).toContainEqual(['email', id])
  })
}

const signedInAs = (id: string, address: string) => ({
  id,
  kind: 'gmail',
  config: { clientId: 'kleia-desktop', address },
  secrets: { '/clientsecret': true, '/refreshtoken': true },
})

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given, And }) => {
    Given(
      'the Emails module offers the kinds {string} and {string}, with the IMAP account {string} and the Gmail account {string} signed in as {string}',
      (_ctx, imap: string, gmail: string, work: string, perso: string, address: string) => {
        vi.clearAllMocks()
        backend.state.calls = { AddAccount: [], UpdateAccount: [], ConnectAccount: [], DiscardConnection: [] }
        backend.state.connect = { address: '', refusal: '' }
        backend.state.modules = [
          {
            id: 'email',
            version: '0.1.0',
            schema: { type: 'object', additionalProperties: false },
            config: {},
            enabled: true,
            accountKinds: { [imap]: { schema: imapSmtpSchema }, [gmail]: gmailKind },
            accounts: [
              {
                id: work,
                kind: imap,
                config: {
                  username: 'alice@work.test',
                  address: 'alice@work.test',
                  imap: { host: 'imap.work.test' },
                  smtp: { host: 'smtp.work.test' },
                },
                secrets: { '/password': true },
              },
              signedInAs(perso, address),
            ],
          },
        ]
      },
    )
    And("Google's sign-in, through the backend, answers with the address {string}", (_ctx, address: string) => {
      backend.state.connect.address = address
    })
  })

  Scenario('a new Gmail account signs in, shows its address read-only, then is saved', ({ When, And, Then }) => {
    When('I open the Emails page', openPage)
    And(
      'I start adding a {string} account {string} with the client ID {string} and the client secret {string}',
      async (_ctx, kind: string, id: string, clientId: string, secret: string) => {
        await startAdding(kind, id, clientId, secret)
      },
    )
    Then('{string} is disabled', isDisabled)
    And('no address can be typed', noAddressTyped)
    When('I click {string}', click)
    Then(
      'the backend is asked to sign {string} in, of kind {string}, with the client ID {string} and the client secret {string}',
      async (_ctx, id: string, kind: string, clientId: string, secret: string) => {
        await waitFor(() => {
          expect(calls('ConnectAccount')).toHaveLength(1)
        })
        const [module, sentId, sentKind, config] = lastCall('ConnectAccount')
        expect([module, sentId, sentKind]).toEqual(['email', id, kind])
        expect(config).toMatchObject({ clientId, clientsecret: secret })
      },
    )
    And('the form shows {string}', shows)
    And('the address shown cannot be edited', noAddressTyped)
    When('I save the account', async () => {
      await userEvent.click(button('Save'))
    })
    Then(
      'the account {string} of kind {string} is sent to the backend with the client ID {string} and the address {string}',
      async (_ctx, id: string, kind: string, clientId: string, address: string) => {
        await waitFor(() => {
          expect(calls('AddAccount')).toHaveLength(1)
        })
        const [module, sentId, sentKind, config] = lastCall('AddAccount')
        expect([module, sentId, sentKind]).toEqual(['email', id, kind])
        expect(config).toMatchObject({ clientId, address })
      },
    )
  })

  Scenario('a refused sign-in shows its error, and the button can be clicked again', ({ Given, When, And, Then }) => {
    Given("Google's sign-in, through the backend, fails with {string}", (_ctx, code: string) => {
      backend.state.connect.refusal = code
    })
    When('I open the Emails page', openPage)
    And(
      'I start adding a {string} account {string} with the client ID {string} and the client secret {string}',
      async (_ctx, kind: string, id: string, clientId: string, secret: string) => {
        await startAdding(kind, id, clientId, secret)
      },
    )
    And('I click {string}', click)
    Then('the error of {string} for the account {string} is shown', async (_ctx, code: string, id: string) => {
      const key = `errors.${code}`
      expect(i18n.exists(key, { lng: 'en' })).toBe(true)
      const message = i18n.getFixedT('en')(key, { account: id })
      const alerts = await within(form()).findAllByRole('alert')
      expect(alerts.map((a) => a.textContent)).toContain(message)
    })
    And('{string} is enabled', isEnabled)
    And('{string} is disabled', isDisabled)
  })

  Scenario('changing the client ID after signing in discards the sign-in', ({ When, And, Then }) => {
    When('I open the Emails page', openPage)
    And(
      'I start adding a {string} account {string} with the client ID {string} and the client secret {string}',
      async (_ctx, kind: string, id: string, clientId: string, secret: string) => {
        await startAdding(kind, id, clientId, secret)
      },
    )
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(button(name))
      await waitFor(() => {
        expect(within(form()).getByText(/alice\.martin@gmail\.test/)).toBeVisible()
      })
    })
    And('I change the client ID to {string}', async (_ctx, clientId: string) => {
      const input = within(form()).getByLabelText('Client ID')
      await userEvent.clear(input)
      await userEvent.type(input, clientId)
    })
    Then('the form no longer shows {string}', (_ctx, text: string) => {
      expect(within(form()).queryByText(text)).toBeNull()
    })
    And('the backend is told to discard the sign-in of {string}', discarded)
    And('{string} is disabled', isDisabled)
  })

  Scenario('closing the form after signing in discards the sign-in', ({ When, And, Then }) => {
    When('I open the Emails page', openPage)
    And(
      'I start adding a {string} account {string} with the client ID {string} and the client secret {string}',
      async (_ctx, kind: string, id: string, clientId: string, secret: string) => {
        await startAdding(kind, id, clientId, secret)
      },
    )
    And('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(button(name))
      await waitFor(() => {
        expect(within(form()).getByText(/alice\.martin@gmail\.test/)).toBeVisible()
      })
    })
    And('I close the form with {string}', click)
    Then('the backend is told to discard the sign-in of {string}', discarded)
    And('no account was saved', () => {
      expect(calls('AddAccount')).toHaveLength(0)
      expect(calls('UpdateAccount')).toHaveLength(0)
    })
  })

  Scenario('a Gmail account already signed in shows its address and offers to sign in again', ({ When, And, Then }) => {
    When('I open the Emails page', openPage)
    And('I edit the account {string}', async (_ctx, id: string) => {
      await userEvent.click(within(row(id)).getByRole('button', { name: 'Edit' }))
    })
    Then('the form shows {string}', shows)
    And('it offers {string}', (_ctx, name: string) => {
      expect(button(name)).toBeEnabled()
    })
    And('{string} is enabled', isEnabled)
  })

  Scenario('the sign-in of a Gmail account is shown in French', ({ When, And, Then }) => {
    When('the Emails page is shown in {string}', async (_ctx, locale: string) => {
      if (!isLocale(locale)) {
        throw new Error(`unknown locale ${locale}`)
      }
      renderInLocale(<SettingsView initialSection="modules" />, locale)
      await waitFor(() => accounts('Comptes'))
    })
    And('I edit the account {string} with {string}', async (_ctx, id: string, name: string) => {
      await userEvent.click(within(row(id, accounts('Comptes'))).getByRole('button', { name }))
    })
    Then('the form shows {string}', shows)
    And('it offers {string}', (_ctx, name: string) => {
      expect(button(name)).toBeEnabled()
    })
  })

  Scenario('an Outlook account signs in with Microsoft, with no client secret to type', ({ Given, When, And, Then }) => {
    Given('the Emails module also offers the kind {string}', (_ctx, kind: string) => {
      const [email] = backend.state.modules as { accountKinds: Record<string, unknown> }[]
      if (email === undefined) {
        throw new Error('no Emails module offered')
      }
      email.accountKinds[kind] = outlookKind
    })
    And("Microsoft's sign-in, through the backend, answers with the address {string}", (_ctx, address: string) => {
      backend.state.connect.address = address
    })
    And(
      'I opened the Emails page and started adding an {string} account {string} with the client ID {string}',
      async (_ctx, kind: string, id: string, clientId: string) => {
        await openPage()
        await userEvent.click(within(accounts()).getByRole('button', { name: 'Add an account' }))
        const picker = within(form()).getByRole('combobox', { name: 'Kind' })
        picker.focus()
        await userEvent.keyboard('{Enter}')
        await userEvent.click(await screen.findByRole('option', { name: kind }))
        await userEvent.type(within(form()).getByLabelText('Name'), id)
        await userEvent.type(within(form()).getByLabelText('Client ID'), clientId)
      },
    )
    When('I click {string}', click)
    Then(
      'the backend is asked to sign {string} in, of kind {string}, with the client ID {string} and no client secret',
      async (_ctx, id: string, kind: string, clientId: string) => {
        await waitFor(() => {
          expect(calls('ConnectAccount')).toHaveLength(1)
        })
        const [module, sentId, sentKind, config] = lastCall('ConnectAccount')
        expect([module, sentId, sentKind]).toEqual(['email', id, kind])
        expect(config).toMatchObject({ clientId })
        expect(config).not.toHaveProperty('clientsecret')
      },
    )
    And('the form shows {string}', shows)
    And('the form has no {string} field', (_ctx, label: string) => {
      expect(within(form()).queryByLabelText(label)).toBeNull()
    })
  })
})
