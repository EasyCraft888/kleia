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

// The apple_mail kind as the backend sends it (E10-9 framing): nothing to
// type; the connect step fills the address in, and the hidden appAccount,
// the id Apple Mail gives the account.
const appleMailKind = {
  schema: {
    type: 'object',
    required: ['appAccount', 'address'],
    properties: {
      appAccount: { type: 'string', minLength: 1, maxLength: 512 },
      address: { type: 'string', format: 'email' },
    },
    additionalProperties: false,
  },
  uiSchema: {
    address: { 'ui:widget': 'connect' },
    appAccount: { 'ui:widget': 'hidden' },
  },
}

// The accounts of Apple Mail the scenarios know, by address: the stable id
// Mail gives each one (its id()).
const mailAccounts: Record<string, string> = {
  'alice@icloud.test': '5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10',
  'alice@home.test': '9A4F6E21-7C3B-4D58-A0E2-6B9C1D3F5E87',
}

// The outlook_classic kind as the backend sends it (E10-12 framing): the
// same fields as apple_mail; the hidden appAccount is the StoreID of the
// Outlook account's delivery store.
const outlookClassicKind = appleMailKind

const kinds: Record<string, unknown> = {
  outlook: outlookKind,
  apple_mail: appleMailKind,
  outlook_classic: outlookClassicKind,
}

interface Identity {
  address: string
  config: Record<string, unknown>
}

type Method = 'AddAccount' | 'UpdateAccount' | 'ConnectAccount' | 'DiscardConnection'

const backend = vi.hoisted(() => {
  const state = {
    modules: [] as unknown[],
    // What ConnectAccount answers: the address Google reports, or a code;
    // identities, when set, are the whole answer (several to pick from).
    connect: { address: '', refusal: '', identities: undefined as Identity[] | undefined },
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
        const { address, refusal, identities } = state.connect
        if (refusal !== '') {
          return cancellable(
            Promise.reject(new Error(refusal, { cause: { code: refusal, params: { account: String(args[1]) } } })),
          )
        }
        return cancellable(Promise.resolve({ identities: identities ?? [{ address, config: { address } }] }))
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

/** The Emails module the backend offers. */
const emailModule = () => {
  const [email] = backend.state.modules as {
    accountKinds: Record<string, unknown>
    accounts: unknown[]
  }[]
  if (email === undefined) {
    throw new Error('no Emails module offered')
  }
  return email
}

const offerKind = (_ctx: unknown, kind: string) => {
  emailModule().accountKinds[kind] = kinds[kind]
}

/** A text of the apple_mail kind, in a locale. */
const appleMail = (locale: 'en' | 'fr', name: string) => {
  const key = `modules.email.kinds.apple_mail.${name}`
  expect(i18n.exists(key, { lng: locale })).toBe(true)
  return i18n.getFixedT(locale)(key)
}

/** A text of the outlook_classic kind, in a locale. */
const outlookClassic = (locale: 'en' | 'fr', name: string) => {
  const key = `modules.email.kinds.outlook_classic.${name}`
  expect(i18n.exists(key, { lng: locale })).toBe(true)
  return i18n.getFixedT(locale)(key)
}

/** Opens the kind picker of the account form and returns the kinds offered. */
const openKindPicker = async () => {
  const picker = within(form()).getByRole('combobox', { name: 'Kind' })
  picker.focus()
  await userEvent.keyboard('{Enter}')
  return (await screen.findAllByRole('option')).map((o) => o.textContent)
}

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given, And }) => {
    Given(
      'the Emails module offers the kinds {string} and {string}, with the IMAP account {string} and the Gmail account {string} signed in as {string}',
      (_ctx, imap: string, gmail: string, work: string, perso: string, address: string) => {
        vi.clearAllMocks()
        backend.state.calls = { AddAccount: [], UpdateAccount: [], ConnectAccount: [], DiscardConnection: [] }
        backend.state.connect = { address: '', refusal: '', identities: undefined }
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
      email.accountKinds[kind] = kinds[kind]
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

  Scenario(
    'an Apple Mail account explains the permission, connects to Mail and saves the Mail account picked',
    ({ Given, When, And, Then }) => {
      Given('the Emails module also offers the kind {string}', offerKind)
      And(
        'Mail, through the backend, answers with the accounts {string} and {string}',
        (_ctx, first: string, second: string) => {
          backend.state.connect.identities = [first, second].map((address) => ({
            address,
            config: { appAccount: mailAccounts[address], address },
          }))
        },
      )
      And(
        'I opened the Emails page and started adding an {string} account {string}',
        async (_ctx, kind: string, id: string) => {
          await openPage()
          await userEvent.click(within(accounts()).getByRole('button', { name: 'Add an account' }))
          await openKindPicker()
          await userEvent.click(await screen.findByRole('option', { name: kind }))
          await userEvent.type(within(form()).getByLabelText('Name'), id)
        },
      )
      When('I click {string}', click)
      Then('the form shows {string}', shows)
      And(
        'the backend is asked to connect {string}, of kind {string}, with nothing typed',
        async (_ctx, id: string, kind: string) => {
          await waitFor(() => {
            expect(calls('ConnectAccount')).toHaveLength(1)
          })
          const [module, sentId, sentKind, config] = lastCall('ConnectAccount')
          expect([module, sentId, sentKind]).toEqual(['email', id, kind])
          expect(
            Object.values((config ?? {}) as Record<string, unknown>).filter((v) => v !== undefined && v !== ''),
          ).toEqual([])
        },
      )
      And('the form offers to pick {string} or {string}', async (_ctx, first: string, second: string) => {
        const picker = await within(form()).findByRole('combobox', {
          name: appleMail('en', 'pick'),
        })
        picker.focus()
        await userEvent.keyboard('{Enter}')
        const offered = (await screen.findAllByRole('option')).map((o) => o.textContent)
        expect(offered).toEqual([first, second])
      })
      When('I pick {string}', async (_ctx, address: string) => {
        await userEvent.click(await screen.findByRole('option', { name: address }))
      })
      And('I save the account', async () => {
        await userEvent.click(button('Save'))
      })
      Then(
        'the account {string} of kind {string} is sent to the backend with the Mail account of {string} and its address',
        async (_ctx, id: string, kind: string, address: string) => {
          await waitFor(() => {
            expect(calls('AddAccount')).toHaveLength(1)
          })
          const [module, sentId, sentKind, config] = lastCall('AddAccount')
          expect([module, sentId, sentKind]).toEqual(['email', id, kind])
          expect(config).toEqual({
            appAccount: mailAccounts[address],
            address,
          })
        },
      )
    },
  )

  Scenario(
    'in French, a refused permission tells where to allow Kleia to control Mail again',
    ({ Given, When, And, Then }) => {
      Given('the Emails module also offers the kind {string}', offerKind)
      And('Mail, through the backend, fails with {string}', (_ctx, code: string) => {
        backend.state.connect.refusal = code
      })
      When('the Emails page is shown in {string}', async (_ctx, locale: string) => {
        if (!isLocale(locale)) {
          throw new Error(`unknown locale ${locale}`)
        }
        renderInLocale(<SettingsView initialSection="modules" />, locale)
        await waitFor(() => accounts('Comptes'))
      })
      And('I start adding, in French, an Apple Mail account {string}', async (_ctx, id: string) => {
        await userEvent.click(
          within(accounts('Comptes')).getByRole('button', {
            name: 'Ajouter un compte',
          }),
        )
        const picker = within(form()).getByRole('combobox', { name: 'Type' })
        picker.focus()
        await userEvent.keyboard('{Enter}')
        await userEvent.click(
          await screen.findByRole('option', {
            name: appleMail('fr', 'label'),
          }),
        )
        await userEvent.type(within(form()).getByLabelText('Nom'), id)
      })
      Then('the form shows, in French, that Mail will open and macOS will ask for the permission', async () => {
        const sentence = appleMail('fr', 'permission')
        expect(sentence).not.toBe(appleMail('en', 'permission'))
        expect(await within(form()).findByText(sentence)).toBeVisible()
      })
      When('I click, in French, the button that connects to Mail', async () => {
        await userEvent.click(button(appleMail('fr', 'connect')))
      })
      Then(
        'the French error of {string} for the account {string} is shown, and it points to {string}',
        async (_ctx, code: string, id: string, place: string) => {
          const key = `errors.${code}`
          expect(i18n.exists(key, { lng: 'fr' })).toBe(true)
          const message = i18n.getFixedT('fr')(key, { account: id })
          expect(message).toContain(place)
          const alerts = await within(form()).findAllByRole('alert')
          expect(alerts.map((a) => a.textContent)).toContain(message)
        },
      )
      And('in English, that error points to {string} and {string}', (_ctx, pane: string, list: string) => {
        const message = i18n.getFixedT('en')('errors.email.automation_denied', { account: 'mac' })
        expect(message).toContain(pane)
        expect(message).toContain(list)
      })
    },
  )

  Scenario(
    'a kind not available on this computer is not offered for a new account, and its account is still listed',
    ({ Given, When, And, Then }) => {
      Given(
        'the Emails module also offers the kind {string}, not available on this computer, with the account {string}',
        (_ctx, kind: string, id: string) => {
          const email = emailModule()
          email.accountKinds[kind] = { ...appleMailKind, available: false }
          email.accounts.push({
            id,
            kind,
            config: {
              appAccount: mailAccounts['alice@icloud.test'],
              address: 'alice@icloud.test',
            },
            secrets: {},
          })
        },
      )
      When('I open the Emails page', openPage)
      And('I start adding an account', async () => {
        await userEvent.click(within(accounts()).getByRole('button', { name: 'Add an account' }))
      })
      Then(
        'the kinds offered are {string} and {string}, not {string}',
        async (_ctx, first: string, second: string, hidden: string) => {
          const offered = await openKindPicker()
          expect(offered).not.toContain(hidden)
          expect(offered).toHaveLength(2)
          expect(offered).toEqual(expect.arrayContaining([first, second]))
        },
      )
      And('the account {string} is still listed', async (_ctx, id: string) => {
        // The kind picker and the form are still open over the list.
        await userEvent.keyboard('{Escape}')
        await userEvent.click(button('Cancel'))
        expect(row(id)).toBeVisible()
      })
    },
  )

  Scenario(
    "in French, a classic Outlook account explains Outlook's programmatic-access warning next to the button that connects to Outlook",
    ({ Given, When, And, Then }) => {
      Given('the Emails module also offers the kind {string}', offerKind)
      And('the Emails page is shown in {string}', async (_ctx, locale: string) => {
        if (!isLocale(locale)) {
          throw new Error(`unknown locale ${locale}`)
        }
        renderInLocale(<SettingsView initialSection="modules" />, locale)
        await waitFor(() => accounts('Comptes'))
      })
      When('I start adding, in French, a classic Outlook account {string}', async (_ctx, id: string) => {
        await userEvent.click(
          within(accounts('Comptes')).getByRole('button', {
            name: 'Ajouter un compte',
          }),
        )
        const picker = within(form()).getByRole('combobox', { name: 'Type' })
        picker.focus()
        await userEvent.keyboard('{Enter}')
        await userEvent.click(
          await screen.findByRole('option', {
            name: outlookClassic('fr', 'label'),
          }),
        )
        await userEvent.type(within(form()).getByLabelText('Nom'), id)
      })
      Then('the form shows, in French, that Outlook may warn that a program is trying to access it', async () => {
        const sentence = outlookClassic('fr', 'permission')
        const english = outlookClassic('en', 'permission')
        expect(english).toContain('Outlook')
        expect(sentence).toContain('Outlook')
        expect(sentence).not.toBe(english)
        expect(await within(form()).findByText(sentence)).toBeVisible()
      })
      And('it offers, in French, the button {string}', (_ctx, english: string) => {
        expect(outlookClassic('en', 'connect')).toBe(english)
        const french = outlookClassic('fr', 'connect')
        expect(french).not.toBe(english)
        expect(button(french)).toBeEnabled()
      })
      And('the backend was not asked to connect yet', () => {
        expect(calls('ConnectAccount')).toHaveLength(0)
      })
    },
  )
})
