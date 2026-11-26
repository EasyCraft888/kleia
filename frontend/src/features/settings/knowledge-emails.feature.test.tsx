import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// A rule of a source, as ports.KnowledgeRule travels (no json tags).
interface Rule {
  Dimension: string
  Value: string
}

// An email source, as KnowledgeService.AddEmailSource takes it (E24-3).
interface EmailSource {
  Kind: string
  Ref: string
  Include: Rule[] | null
  Exclude: Rule[] | null
}

// An email account as KnowledgeService.EmailAccounts lists it (E24-7): its
// id (the account name of ADR 0019), its kind, and why it cannot be
// indexed yet ('' when it can).
interface EmailAccount {
  id: string
  kind: string
  indexable: boolean
  reason: string
}

// An email source of a scope, as KnowledgeService.Get shows it (E24-7).
interface EmailSourceView {
  account: string
  include: { dimension: string; value: string }[]
  exclude: { dimension: string; value: string }[]
}

// The store of the section, as KnowledgeService.Get reports it; `remote` is
// ports.LeavesMachine(url, trusted) (E24-7).
interface StoreState {
  kind: string
  url: string
  collection: string
  trusted: boolean
  remote: boolean
  consentedAt: string
  error: string
}

const LOCAL_STORE: StoreState = vi.hoisted(() => ({
  kind: '',
  url: '',
  collection: '',
  trusted: false,
  remote: false,
  consentedAt: '0001-01-01T00:00:00Z',
  error: '',
}))

const backend = vi.hoisted(() => {
  const state = {
    accounts: [] as EmailAccount[],
    folders: {} as Record<string, string[]>,
    emails: [] as EmailSourceView[],
    providers: [] as { id: string; remote: boolean }[],
    embedder: { provider: '', model: '', dimensions: 0 },
    store: { kind: '', url: '', collection: '', trusted: false, remote: false, consentedAt: '', error: '' },
    calls: [] as [string, unknown[]][],
    listeners: new Map<string, (event: { data: unknown }) => void>(),
  }
  const record =
    (name: string) =>
    (...args: unknown[]) => {
      state.calls.push([name, args])
      return Promise.resolve()
    }
  return {
    state,
    knowledge: {
      Get: () =>
        Promise.resolve({
          scopes: [{ id: 'default', name: 'Default', default: true, sources: [], emails: state.emails }],
          providers: state.providers,
          embedder: state.embedder,
          store: state.store,
          progress: { state: 'idle', files: 0, done: 0 },
        }),
      EmailAccounts: () => Promise.resolve(state.accounts),
      EmailFolders: (account: string) => Promise.resolve(state.folders[account] ?? []),
      AddEmailSource: record('addEmail'),
      Choose: () => Promise.resolve([]),
      AddScopeSources: record('add'),
      RemoveScopeSource: record('remove'),
      CreateScope: record('create'),
      RenameScope: record('rename'),
      DeleteScope: record('delete'),
      ExcludePaths: record('exclude'),
      IncludePath: record('include'),
      SetEmbedder: record('setEmbedder'),
      SetStore: record('setStore'),
      SetStoreKey: record('setStoreKey'),
      TestStore: record('testStore'),
      TestEmbedder: () => Promise.resolve({ dimensions: 0 }),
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
      // The Emails module and its accounts, for "Reconnect".
      Modules: () =>
        Promise.resolve([
          {
            id: 'email',
            version: '0.1.0',
            schema: { type: 'object', additionalProperties: false },
            config: {},
            enabled: true,
            accountKinds: {
              imap_smtp: {
                schema: {
                  type: 'object',
                  properties: { address: { type: 'string', format: 'email' } },
                  additionalProperties: false,
                },
              },
            },
            accounts: [{ id: 'work', kind: 'imap_smtp', config: { address: 'me@work.example' }, secrets: {} }],
          },
        ]),
    },
    models: { List: () => Promise.resolve([]) },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice', () => backend.knowledge)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      backend.state.listeners.set(name, listener)
      return () => backend.state.listeners.delete(name)
    },
  },
}))

const feature = await loadFeature('./knowledge-emails.feature')

/** The reference date of the feature: the UI computes the since presets from it. */
const TODAY = new Date(2026, 10, 26, 12, 0)

const LEAVES = 'The content of your indexed emails is sent to'

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

function emit(name: string, data: unknown) {
  const listener = backend.state.listeners.get(name)
  if (listener === undefined) {
    throw new Error(`nobody listens to ${name}`)
  }
  act(() => {
    listener({ data })
  })
}

async function openSection() {
  const name = 'Semantic search'
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('heading', { level: 3, name: 'Search scopes' })
}

const scopeArticle = (name: string) => screen.getByRole('article', { name })
const addDialog = () => screen.getByRole('dialog', { name: 'Add emails' })

async function openAddEmails(scope: string) {
  await openSection()
  await userEvent.click(within(scopeArticle(scope)).getByRole('button', { name: 'Add emails' }))
  await waitFor(() => {
    expect(addDialog()).toBeVisible()
  })
}

interface Choice {
  scope: string
  account: string
  folders: string[]
  excludedSender?: string
  preset?: string
}

/** Fills the "Add emails" dialog of a scope and clicks its "Save". */
async function addEmails({ scope, account, folders, excludedSender, preset }: Choice) {
  await openAddEmails(scope)
  await userEvent.click(within(addDialog()).getByRole('radio', { name: account }))
  for (const folder of folders) {
    await userEvent.click(await within(addDialog()).findByRole('checkbox', { name: folder }))
  }
  if (excludedSender !== undefined) {
    await userEvent.type(within(addDialog()).getByRole('textbox', { name: 'Senders to exclude' }), excludedSender)
  }
  if (preset !== undefined) {
    await userEvent.click(within(addDialog()).getByRole('button', { name: preset }))
  }
  await userEvent.click(within(addDialog()).getByRole('button', { name: 'Save' }))
}

/** The open dialogs (and alert dialogs) that say `text`. */
const dialogsSaying = (text: string | RegExp) =>
  [...screen.queryAllByRole('dialog'), ...screen.queryAllByRole('alertdialog')].filter(
    (d) => within(d).queryByText(text) !== null,
  )

const byRule = (a: Rule, b: Rule) => `${a.Dimension}=${a.Value}`.localeCompare(`${b.Dimension}=${b.Value}`)

/** The row of the email source of an account in the default scope. */
function emailRow(account: string): HTMLElement {
  const row = within(scopeArticle('Default'))
    .getAllByRole('listitem')
    .find((li) => within(li).queryByText(account, { exact: true }) !== null)
  if (row === undefined) {
    throw new Error(`no email source of ${account}`)
  }
  return row
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
    backend.state.emails = []
    backend.state.store = { ...LOCAL_STORE }
  })
  AfterEachScenario(() => {
    vi.useRealTimers()
  })

  Background(({ Given, And }) => {
    Given('today is 2026-11-26', () => {
      vi.useFakeTimers({ toFake: ['Date'] })
      vi.setSystemTime(TODAY)
    })
    And('the email accounts:', (_ctx, table: Record<'account' | 'kind' | 'indexable' | 'reason', string>[]) => {
      backend.state.accounts = table.map((r) => ({
        id: r.account,
        kind: r.kind,
        indexable: r.indexable === 'yes',
        reason: r.reason,
      }))
    })
    And('the account "work" has the folders "INBOX", "Archive" and "Newsletters"', () => {
      backend.state.folders = { work: ['INBOX', 'Archive', 'Newsletters'] }
    })
    And('the configured providers "openai" (remote) and "lmstudio" (local)', () => {
      backend.state.providers = [
        { id: 'openai', remote: true },
        { id: 'lmstudio', remote: false },
      ]
    })
    And('the embedder is "lmstudio" and the index is on this computer', () => {
      backend.state.embedder = { provider: 'lmstudio', model: 'nomic-embed-text', dimensions: 768 }
      backend.state.store = { ...LOCAL_STORE }
    })
  })

  const savedExactly = (scope: string, account: string, table: Record<'rule' | 'dimension' | 'value', string>[]) => {
    const saved = calls('addEmail')
    expect(saved).toHaveLength(1)
    const [id, source] = saved[0] as [string, EmailSource]
    expect(id).toBe(scope === 'Default' ? 'default' : scope)
    expect(source.Kind).toBe('email')
    expect(source.Ref).toBe(account)
    const want = (rule: string) =>
      table
        .filter((r) => r.rule === rule)
        .map((r) => ({ Dimension: r.dimension, Value: r.value }))
        .sort(byRule)
    expect([...(source.Include ?? [])].sort(byRule)).toEqual(want('include'))
    expect([...(source.Exclude ?? [])].sort(byRule)).toEqual(want('exclude'))
  }

  Scenario('an IMAP source is saved with exactly the rules chosen', ({ When, Then }) => {
    When(
      'I add to the scope {string} the emails of {string} in the folders {string} and {string}, excluding the sender {string}, with the preset {string}',
      async (_ctx, scope: string, account: string, a: string, b: string, sender: string, preset: string) => {
        await addEmails({ scope, account, folders: [a, b], excludedSender: sender, preset })
      },
    )
    Then(
      'the scope {string} gets the email source of {string} with exactly the rules:',
      async (_ctx, scope: string, account: string, table: Record<'rule' | 'dimension' | 'value', string>[]) => {
        await waitFor(() => {
          savedExactly(scope, account, table)
        })
      },
    )
  })

  Scenario('accounts that cannot be indexed yet are greyed with their reason', ({ When, Then, And }) => {
    When('I open "Add emails" in the scope {string}', async (_ctx, scope: string) => {
      await openAddEmails(scope)
    })
    Then('the account {string} can be picked', (_ctx, account: string) => {
      expect(within(addDialog()).getByRole('radio', { name: account })).toBeEnabled()
    })
    And('the account {string} can be picked', (_ctx, account: string) => {
      expect(within(addDialog()).getByRole('radio', { name: account })).toBeEnabled()
    })
    And('the accounts are greyed with their reason:', (_ctx, table: Record<'account' | 'reason', string>[]) => {
      expect(table).toHaveLength(2)
      for (const { account, reason } of table) {
        const radio = within(addDialog()).getByRole('radio', { name: account })
        expect(radio).toBeDisabled()
        expect(radio).toHaveAccessibleDescription(reason)
      }
    })
    And('the since date is {string}', (_ctx, date: string) => {
      expect(within(addDialog()).getByLabelText('Since')).toHaveValue(date)
    })
  })

  Scenario(
    'with a remote embedder, saving warns where the emails go, and Cancel saves nothing',
    ({ Given, When, Then, And }) => {
      Given('the embedder is {string}', (_ctx, provider: string) => {
        backend.state.embedder = { provider, model: 'text-embedding-3-small', dimensions: 1536 }
      })
      When(
        'I add to the scope {string} the emails of {string} in the folder {string}',
        async (_ctx, scope: string, account: string, folder: string) => {
          await addEmails({ scope, account, folders: [folder] })
        },
      )
      Then('a confirmation says {string}', async (_ctx, text: string) => {
        await waitFor(() => {
          expect(dialogsSaying(text)).toHaveLength(1)
        })
      })
      And('no email source is saved yet', () => {
        expect(calls('addEmail')).toEqual([])
      })
      When('I click "Cancel" in the confirmation', async () => {
        const [confirmation] = dialogsSaying(new RegExp(LEAVES))
        if (confirmation === undefined) {
          throw new Error('no confirmation')
        }
        await userEvent.click(within(confirmation).getByRole('button', { name: 'Cancel' }))
      })
      Then('no email source is saved', async () => {
        await waitFor(() => {
          expect(dialogsSaying(new RegExp(LEAVES))).toEqual([])
        })
        expect(calls('addEmail')).toEqual([])
      })
    },
  )

  Scenario('a trusted store and a local embedder save without a warning', ({ Given, When, Then, And }) => {
    Given('the index is on the Qdrant server {string}, marked trusted', (_ctx, url: string) => {
      backend.state.store = { ...LOCAL_STORE, kind: 'qdrant', url, collection: 'kleia', trusted: true, remote: false }
    })
    When(
      'I add to the scope {string} the emails of {string} in the folder {string}',
      async (_ctx, scope: string, account: string, folder: string) => {
        await addEmails({ scope, account, folders: [folder] })
      },
    )
    Then('no confirmation says that the emails leave the computer', () => {
      expect(screen.queryByText(new RegExp(LEAVES))).toBeNull()
    })
    And(
      'the scope {string} gets the email source of {string} with exactly the rules:',
      async (_ctx, scope: string, account: string, table: Record<'rule' | 'dimension' | 'value', string>[]) => {
        await waitFor(() => {
          savedExactly(scope, account, table)
        })
      },
    )
  })

  Scenario('a malformed sender shows its message and blocks the save', ({ When, Then, And }) => {
    When(
      'I add to the scope {string} the emails of {string} in the folder {string}, excluding the sender {string}',
      async (_ctx, scope: string, account: string, folder: string, sender: string) => {
        await addEmails({ scope, account, folders: [folder], excludedSender: sender })
      },
    )
    Then('the dialog "Add emails" shows {string}', async (_ctx, message: string) => {
      expect(await within(addDialog()).findByText(message)).toBeVisible()
    })
    And('no email source is saved', () => {
      expect(calls('addEmail')).toEqual([])
    })
  })

  Scenario(
    'an email source shows the progress of its account, then its failure with Reconnect',
    ({ Given, When, And, Then }) => {
      Given('the scope "Default" holds the emails of {string}', (_ctx, account: string) => {
        backend.state.emails = [{ account, include: [{ dimension: 'folder', value: 'INBOX' }], exclude: [] }]
      })
      When('I open the section "Semantic search"', openSection)
      And('the indexer reports {int} of {int} emails done for {string}', (_ctx, done: number, total: number, account: string) => {
        emit('knowledge:progress', {
          state: 'indexing',
          files: 0,
          done: 0,
          accounts: [{ kind: 'email', account, total, done }],
        })
      })
      Then('the email source {string} shows {string}', async (_ctx, account: string, text: string) => {
        await waitFor(() => {
          expect(within(emailRow(account)).getByText(text)).toBeVisible()
        })
      })
      When(
        'the indexer reports that {string} failed with the code {string}',
        (_ctx, account: string, code: string) => {
          emit('knowledge:progress', {
            state: 'idle',
            files: 0,
            done: 0,
            accounts: [{ kind: 'email', account, total: 40, done: 12 }],
            failures: [{ kind: 'email', account, code }],
          })
        },
      )
      Then(
        'the email source {string} shows {string} with "Reconnect"',
        async (_ctx, account: string, text: string) => {
          await waitFor(() => {
            expect(within(emailRow(account)).getByText(text)).toBeVisible()
          })
          expect(within(emailRow(account)).getByRole('button', { name: 'Reconnect' })).toBeVisible()
        },
      )
      When('I click "Reconnect" on the email source {string}', async (_ctx, account: string) => {
        await userEvent.click(within(emailRow(account)).getByRole('button', { name: 'Reconnect' }))
      })
      Then('the page "Emails" is open on the account {string}', async (_ctx, account: string) => {
        expect(await screen.findByRole('dialog', { name: `Edit the account “${account}”` })).toBeVisible()
        // The modal dialog hides the page from the accessibility tree.
        expect(screen.getByRole('heading', { level: 2, name: 'Emails', hidden: true })).toBeVisible()
      })
    },
  )
})
