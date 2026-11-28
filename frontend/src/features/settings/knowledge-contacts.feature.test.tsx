import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// A rule of a source, as ports.KnowledgeRule travels (no json tags).
interface Rule {
  Dimension: string
  Value: string
}

// A source, as KnowledgeService.AddContactSource and AddEmailSource take it.
interface ScopeSource {
  Kind: string
  Ref: string
  Include: Rule[] | null
  Exclude: Rule[] | null
}

// A contact or email source of a scope, as KnowledgeService.Get shows it.
interface SourceView {
  account: string
  include: { dimension: string; value: string }[]
  exclude: { dimension: string; value: string }[]
}

// A contact or a group, as KnowledgeService.ContactLookup lists it (E28-6).
interface Pick {
  kind: string
  ref: string
  name: string
  account: string
  addresses: string[]
}

const backend = vi.hoisted(() => {
  const state = {
    groups: [] as Pick[],
    people: [] as Pick[],
    contacts: [] as SourceView[],
    emails: [] as SourceView[],
    progress: { state: 'idle', files: 0, done: 0 } as Record<string, unknown>,
    calls: [] as [string, unknown[]][],
  }
  const record =
    (name: string) =>
    (...args: unknown[]) => {
      state.calls.push([name, args])
      return Promise.resolve()
    }
  const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
  return {
    state,
    knowledge: {
      Get: () =>
        Promise.resolve({
          scopes: [
            {
              id: 'default',
              name: 'Default',
              default: true,
              sources: [],
              emails: state.emails,
              contacts: state.contacts,
            },
          ],
          providers: [{ id: 'lmstudio', remote: false }],
          embedder: { provider: 'lmstudio', model: 'nomic-embed-text', dimensions: 768 },
          store: { kind: '', url: '', collection: '', trusted: false, remote: false, consentedAt: '', error: '' },
          progress: state.progress,
        }),
      ContactAccounts: () => Promise.resolve([{ id: 'people', kind: 'google' }]),
      ContactGroups: () => Promise.resolve(state.groups),
      ContactLookup: (text: string) =>
        Promise.resolve([...state.people, ...state.groups].filter((p) => fold(p.name).includes(fold(text)))),
      ContactLabels: (rules: { dimension: string; value: string }[]) =>
        Promise.resolve(
          rules.map((r) => {
            const name = [...state.people, ...state.groups].find((p) => p.ref === r.value)?.name
            return name === undefined ? { name: '', status: 'gone' } : { name, status: 'found' }
          }),
        ),
      AddContactSource: record('addContact'),
      RemoveContactSource: (...args: unknown[]) => {
        state.calls.push(['removeContact', args])
        state.contacts = []
        return Promise.resolve()
      },
      ReplaceContactSource: record('replaceContact'),
      EmailAccounts: () => Promise.resolve([{ id: 'work', kind: 'imap_smtp', indexable: true, reason: '' }]),
      EmailFolders: () => Promise.resolve(['INBOX']),
      AddEmailSource: record('addEmail'),
      ReplaceEmailSource: record('replaceEmail'),
      Choose: () => Promise.resolve([]),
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
      Modules: () => Promise.resolve([]),
    },
    models: { List: () => Promise.resolve([]) },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice', () => backend.knowledge)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./knowledge-contacts.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

async function openSection() {
  const name = 'Semantic search'
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('heading', { level: 3, name: 'Search scopes' })
}

const scopeArticle = (name: string) => screen.getByRole('article', { name })
const dialog = (name: string) => screen.getByRole('dialog', { name })

const byRule = (a: Rule, b: Rule) => `${a.Dimension}=${a.Value}`.localeCompare(`${b.Dimension}=${b.Value}`)

/** The one source saved through `call`, with exactly the rules of the table. */
function savedExactly(
  call: string,
  kind: string,
  account: string,
  table: Record<'rule' | 'dimension' | 'value', string>[],
) {
  const saved = calls(call)
  expect(saved).toHaveLength(1)
  const [id, source] = saved[0] as [string, ScopeSource]
  expect(id).toBe('default')
  expect(source.Kind).toBe(kind)
  expect(source.Ref).toBe(account)
  const want = (rule: string) =>
    table
      .filter((r) => r.rule === rule)
      .map((r) => ({ Dimension: r.dimension, Value: r.value }))
      .sort(byRule)
  expect([...(source.Include ?? [])].sort(byRule)).toEqual(want('include'))
  expect([...(source.Exclude ?? [])].sort(byRule)).toEqual(want('exclude'))
}

/** The row of a source of the default scope, by its account and what it shows. */
function row(account: string, holding: string): HTMLElement {
  const found = within(scopeArticle('Default'))
    .getAllByRole('listitem')
    .find((li) => within(li).queryByText(account, { exact: true }) !== null && li.textContent.includes(holding))
  if (found === undefined) {
    throw new Error(`no source of ${account} showing ${holding}`)
  }
  return found
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
    backend.state.contacts = []
    backend.state.emails = []
    backend.state.progress = { state: 'idle', files: 0, done: 0 }
  })

  Background(({ Given, And }) => {
    Given('the contacts account "people" with the groups "Family" and "Clients"', () => {
      backend.state.groups = ['Family', 'Clients'].map((name) => ({
        kind: 'group',
        ref: `people.s:grp-${name}`,
        name,
        account: 'people',
        addresses: [],
      }))
    })
    And('the contacts:', (_ctx, table: Record<'name' | 'addresses', string>[]) => {
      backend.state.people = table.map((r) => ({
        kind: 'contact',
        ref: `people.s:${r.name.split(' ')[0]?.toLowerCase() ?? ''}`,
        name: r.name,
        account: 'people',
        addresses: r.addresses === '' ? [] : [r.addresses],
      }))
    })
    And('the email account "work"', () => undefined)
    And('the embedder is local and the index is on this computer', () => undefined)
  })

  Scenario('a contact source is saved with the groups chosen', ({ When, Then }) => {
    When(
      'I add to the scope {string} the contacts of {string}, leaving out the group {string}',
      async (_ctx, scope: string, account: string, group: string) => {
        await openSection()
        await userEvent.click(within(scopeArticle(scope)).getByRole('button', { name: 'Add contacts' }))
        const add = dialog('Add contacts')
        await userEvent.click(within(add).getByRole('radio', { name: account }))
        const out = await within(add).findByRole('group', { name: 'Groups to leave out' })
        await userEvent.click(within(out).getByRole('checkbox', { name: group }))
        await userEvent.click(within(add).getByRole('button', { name: 'Save' }))
      },
    )
    Then(
      'the scope "Default" gets the contact source of {string} with exactly the rules:',
      async (_ctx, account: string, table: Record<'rule' | 'dimension' | 'value', string>[]) => {
        await waitFor(() => {
          savedExactly('addContact', 'contact', account, table)
        })
      },
    )
  })

  Scenario(
    'a contact source shows what it keeps and its progress, and can be removed',
    ({ Given, And, When, Then }) => {
      Given(
        'the scope "Default" holds the contacts of {string}, only the group {string}',
        (_ctx, account: string, group: string) => {
          backend.state.contacts = [
            { account, include: [{ dimension: 'group', value: `people.s:grp-${group}` }], exclude: [] },
          ]
        },
      )
      And(
        'the indexer has indexed {int} of the {int} contacts of {string}',
        (_ctx, done: number, total: number, account: string) => {
          backend.state.progress = {
            state: 'indexing',
            files: 0,
            done: 0,
            accounts: [{ kind: 'contact', account, total, done }],
          }
        },
      )
      When('I open the section "Semantic search"', openSection)
      Then('the contact source of {string} keeps {string}', async (_ctx, account: string, group: string) => {
        await waitFor(() => {
          expect(row(account, group)).toBeVisible()
        })
      })
      And('it shows {string}', (_ctx, text: string) => {
        expect(within(row('people', 'Family')).getByText(text)).toBeVisible()
      })
      When('I remove the contacts of {string}', async (_ctx, account: string) => {
        await userEvent.click(
          within(scopeArticle('Default')).getByRole('button', { name: `Remove the contacts of ${account}` }),
        )
      })
      Then('the contact source of {string} is removed from the scope "Default"', async (_ctx, account: string) => {
        await waitFor(() => {
          expect(calls('removeContact')).toHaveLength(1)
        })
        const [id, source] = calls('removeContact')[0] as [string, ScopeSource]
        expect(id).toBe('default')
        expect(source).toMatchObject({ Kind: 'contact', Ref: account })
        await waitFor(() => {
          expect(
            within(scopeArticle('Default')).queryByRole('button', { name: `Remove the contacts of ${account}` }),
          ).toBeNull()
        })
      })
    },
  )

  Scenario('an email source includes a contact and excludes a group, picked by their names', ({ When, And, Then }) => {
    When('I open "Add emails" in the scope "Default" and pick the account {string}', async (_ctx, account: string) => {
      await openSection()
      await userEvent.click(within(scopeArticle('Default')).getByRole('button', { name: 'Add emails' }))
      await userEvent.click(within(dialog('Add emails')).getByRole('radio', { name: account }))
    })
    And('I include the contact found by {string}', async (_ctx, text: string) => {
      const add = dialog('Add emails')
      await userEvent.type(await within(add).findByRole('textbox', { name: 'Contacts and groups to include' }), text)
      await userEvent.click(await within(add).findByRole('button', { name: /^Ana Lima · ana@acme\.test$/ }))
      expect(await within(add).findByText('Ana Lima')).toBeVisible()
    })
    And('I exclude the group found by {string}', async (_ctx, text: string) => {
      const add = dialog('Add emails')
      await userEvent.type(within(add).getByRole('textbox', { name: 'Contacts and groups to exclude' }), text)
      await userEvent.click(await within(add).findByRole('button', { name: /^Group Family · people$/ }))
      expect(await within(add).findByText('Family')).toBeVisible()
    })
    And('I save the emails, keeping all the mail', async () => {
      await userEvent.click(within(dialog('Add emails')).getByRole('button', { name: 'All the mail' }))
      await userEvent.click(within(dialog('Add emails')).getByRole('button', { name: 'Save' }))
    })
    Then(
      'the scope "Default" gets the email source of {string} with exactly the rules:',
      async (_ctx, account: string, table: Record<'rule' | 'dimension' | 'value', string>[]) => {
        await waitFor(() => {
          savedExactly('addEmail', 'email', account, table)
        })
      },
    )
  })

  Scenario(
    'an email source shows the names of its contacts, and a rule that no longer resolves',
    ({ Given, And, When, Then }) => {
      Given(
        'the scope "Default" holds the emails of {string} including the contacts {string} and {string}',
        (_ctx, account: string, a: string, b: string) => {
          backend.state.emails = [
            {
              account,
              include: [
                { dimension: 'contact', value: a },
                { dimension: 'contact', value: b },
              ],
              exclude: [],
            },
          ]
        },
      )
      And('the last pass could not resolve a contact rule of {string}', (_ctx, account: string) => {
        backend.state.progress = {
          state: 'idle',
          files: 0,
          done: 0,
          failures: [
            {
              kind: 'email',
              account,
              code: 'knowledge.contact_unresolved',
              rule: 'people.s:gone',
              dimension: 'contact',
            },
          ],
        }
      })
      When('I open the section "Semantic search"', openSection)
      Then('it says {string}', async (_ctx, text: string) => {
        expect(await within(scopeArticle('Default')).findByText(text)).toBeVisible()
      })
      When('I edit the emails of {string}', async (_ctx, account: string) => {
        await userEvent.click(
          within(scopeArticle('Default')).getByRole('button', { name: `Edit the emails of ${account}` }),
        )
      })
      Then('the included contacts are {string} and {string}', async (_ctx, a: string, b: string) => {
        const edit = screen.getByRole('dialog', { name: /Edit the emails of/ })
        expect(await within(edit).findByText(a)).toBeVisible()
        expect(await within(edit).findByText(b)).toBeVisible()
      })
    },
  )
})
