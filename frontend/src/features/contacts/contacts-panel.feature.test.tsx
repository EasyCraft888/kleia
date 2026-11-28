import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ContactsPanel } from './index'

// A contact as Kleia holds it in the fake: what the List and Get methods of
// the ContactsService binding answer from (the JSON of wails.ContactItem
// and wails.ContactCard).
interface HeldContact {
  ref: string
  account: string
  name: string
  organization: string
  email: string
  group: string
  jobTitle: string
  phone: string
  address: string
  birthday: string
  gone: boolean
}

// What a contact's notes hold in the fake: the card must never show it.
const NOTES = 'SECRET-NOTES'

// Kleia's side: the Sources, List and Get methods of the ContactsService
// binding, and the system's OpenURL.
const backend = vi.hoisted(() => {
  const state = {
    contacts: [] as HeldContact[],
    failures: [] as { account: string; error: { code: string; params: Record<string, string> } }[],
    noSource: false,
    opened: [] as string[],
    asked: [] as [string, string, string][],
  }
  const reject = (code: string) => {
    const cause = { code, params: {} }
    return Promise.reject(new Error(code, { cause }))
  }
  const accounts = () =>
    [...new Set([...state.contacts.map((c) => c.account), ...state.failures.map((f) => f.account)])].sort()
  const groupRef = (account: string, group: string) => `${account}.0000000000000000:${group}`
  return {
    state,
    service: {
      Accounts: () => Promise.resolve([]),
      Sources: () =>
        state.noSource
          ? reject('contacts.no_account')
          : Promise.resolve(accounts().map((id) => ({ id, kind: 'google', address: `${id}@example.test` }))),
      List: (account: string, group: string, text: string) => {
        state.asked.push([account, group, text])
        if (state.noSource) {
          return reject('contacts.no_account')
        }
        const asked = accounts().filter((a) => account === '' || a === account)
        const failing = state.failures.filter((f) => asked.includes(f.account))
        const read = asked.filter((a) => !failing.some((f) => f.account === a))
        const contacts = state.contacts
          .filter((c) => read.includes(c.account))
          .filter((c) => group === '' || groupRef(c.account, c.group) === group)
          .filter((c) => text === '' || `${c.name} ${c.email}`.toLowerCase().includes(text.toLowerCase()))
          .sort((a, b) => a.name.localeCompare(b.name))
          .map((c) => ({ ref: c.ref, name: c.name, organization: c.organization, email: c.email, account: c.account }))
        const groups = [
          ...new Map(
            state.contacts
              .filter((c) => read.includes(c.account) && c.group !== '')
              .map((c) => [
                groupRef(c.account, c.group),
                { ref: groupRef(c.account, c.group), name: c.group, account: c.account },
              ]),
          ).values(),
        ]
        return Promise.resolve({ contacts, groups, errors: failing, truncated: false })
      },
      Get: (ref: string) => {
        const c = state.contacts.find((x) => x.ref === ref)
        if (c === undefined || c.gone) {
          return reject('contacts.contact_not_found')
        }
        const [street = '', city = ''] = c.address.split(', ')
        return Promise.resolve({
          ref: c.ref,
          name: c.name,
          nickname: '',
          organization: c.organization,
          jobTitle: c.jobTitle,
          emails: c.email === '' ? [] : [{ value: c.email, label: 'work' }],
          phones: c.phone === '' ? [] : [{ value: c.phone, label: 'mobile' }],
          addresses: c.address === '' ? [] : [{ street, city, region: '', postalCode: '', country: '', label: 'home' }],
          birthday: c.birthday,
          notes: NOTES,
          urls: [],
          groups: c.group === '' ? [] : [c.group],
          account: c.account,
          kind: 'google',
          address: `${c.account}@example.test`,
        })
      },
    },
    runtime: {
      Browser: {
        OpenURL: (url: string) => {
          state.opened.push(url)
          return Promise.resolve()
        },
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/contactsservice', () => backend.service)
vi.mock('@wailsio/runtime', () => backend.runtime)

const feature = await loadFeature('./contacts-panel.feature')

function cell(row: Record<string, string>, column: string): string {
  const value = row[column]
  if (value === undefined) {
    throw new Error(`the table has no column ${column}`)
  }
  return value
}

function hold(_ctx: unknown, rows: Record<string, string>[]) {
  backend.state.contacts = rows.map((r, i) => ({
    ref: `${cell(r, 'account')}.0000000000000000:c${String(i)}`,
    account: cell(r, 'account'),
    name: cell(r, 'name'),
    organization: cell(r, 'organization'),
    email: cell(r, 'email'),
    group: cell(r, 'group'),
    jobTitle: '',
    phone: '',
    address: '',
    birthday: '',
    gone: false,
  }))
}

function held(name: string): HeldContact {
  const c = backend.state.contacts.find((x) => x.name === name)
  if (c === undefined) {
    throw new Error(`no contact ${name}`)
  }
  return c
}

let opened = 0

function openPanel(_ctx: unknown, locale: string) {
  if (!isLocale(locale)) {
    throw new Error(`no locale ${locale}`)
  }
  renderInLocale(
    <ContactsPanel
      onOpenSettings={() => {
        opened++
      }}
    />,
    locale,
  )
}

/** The rows of the list as the user reads them. */
function rows(): Record<string, string>[] {
  const list = screen.queryByRole('list', { name: 'Contacts' })
  if (list === null) {
    return []
  }
  return within(list)
    .getAllByRole('listitem')
    .map((li) => {
      // The button holds the name and the account on its first line, then
      // the organization and the email, each when there is one.
      const [head, ...rest] = [...(li.querySelector('button')?.children ?? [])]
      const name = head?.children[0]?.textContent ?? ''
      const account = head?.children[1]?.textContent ?? ''
      const lines = rest.map((s) => s.textContent)
      const email = lines.find((l) => l.includes('@')) ?? ''
      const organization = lines.find((l) => !l.includes('@')) ?? ''
      return { name, organization, email, account }
    })
}

async function lists(_ctx: unknown, table: Record<string, string>[]) {
  await waitFor(
    () => {
      expect(rows()).toEqual(
        table.map((r) => ({
          name: cell(r, 'name'),
          organization: cell(r, 'organization'),
          email: cell(r, 'email'),
          account: cell(r, 'account'),
        })),
      )
    },
    { timeout: 2000 },
  )
}

async function alertSays(_ctx: unknown, text: string) {
  await waitFor(() => {
    expect(
      screen
        .getAllByRole('alert')
        .map((a) => a.textContent)
        .join(' '),
    ).toContain(text)
  })
}

async function openContact(_ctx: unknown, name: string) {
  await userEvent.click(await screen.findByRole('button', { name: new RegExp(name) }))
}

async function cardShows(_ctx: unknown, table: Record<string, string>[]) {
  await screen.findByRole('heading')
  for (const r of table) {
    expect(screen.getByText(cell(r, 'text'), { exact: false })).toBeVisible()
  }
}

async function holdsOnly(_ctx: unknown, name: string) {
  await waitFor(() => {
    expect(rows().map((r) => r['name'])).toEqual([name])
  })
}

function details(_ctx: unknown, name: string, jobTitle: string, phone: string, address: string, birthday: string) {
  Object.assign(held(name), { jobTitle, phone, address, birthday })
}

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  BeforeEachScenario(() => {
    backend.state.contacts = []
    backend.state.failures = []
    backend.state.noSource = false
    backend.state.opened = []
    backend.state.asked = []
    opened = 0
  })

  Scenario('the contacts of two sources are listed by name', ({ Given, When, Then }) => {
    Given('the contacts sources hold:', hold)
    When('the user opens the contacts panel in {string}', openPanel)
    Then('the panel lists, in order:', lists)
  })

  Scenario('the search narrows the list, read again by Kleia', ({ Given, And, When, Then }) => {
    Given('the contacts sources hold:', hold)
    And('the user opened the contacts panel in {string}', openPanel)
    When('the user searches {string}', async (_ctx, text: string) => {
      await screen.findByRole('list', { name: 'Contacts' })
      await userEvent.type(screen.getByRole('searchbox', { name: 'Search the contacts' }), text)
    })
    Then('the panel lists, in order:', lists)
    And(
      'Kleia was last asked for the account {string}, the group {string} and the text {string}',
      (_ctx, account: string, group: string, text: string) => {
        expect(backend.state.asked.at(-1)).toEqual([account, group, text])
      },
    )
  })

  Scenario('the account and the group filters narrow the list', ({ Given, And, When, Then }) => {
    Given('the contacts sources hold:', hold)
    And('the user opened the contacts panel in {string}', openPanel)
    When('the user picks the account {string}', async (_ctx, option: string) => {
      await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Account' }), option)
    })
    Then('the panel lists, in order:', lists)
    When('the user picks the group {string}', async (_ctx, option: string) => {
      await waitFor(() => {
        expect(
          within(screen.getByRole('combobox', { name: 'Group' })).queryByRole('option', { name: 'Team' }),
        ).toBeNull()
      })
      await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Group' }), option)
    })
    Then('the list holds only {string}', holdsOnly)
  })

  Scenario("a contact's card shows its details, its phones and emails as links", ({ Given, And, When, Then }) => {
    Given('the contacts sources hold:', hold)
    And(
      'the contact {string} has the job title {string}, the phone {string}, the address {string} and the birthday {string}',
      details,
    )
    And('the user opened the contacts panel in {string}', openPanel)
    When('the user opens the contact {string}', openContact)
    Then('the keyboard focus is on the heading {string}', async (_ctx, name: string) => {
      const heading = await screen.findByRole('heading', { name })
      await waitFor(() => {
        expect(heading).toHaveFocus()
      })
    })
    And('the card shows:', cardShows)
    And('the card links:', (_ctx, table: Record<string, string>[]) => {
      for (const r of table) {
        expect(screen.getByRole('link', { name: cell(r, 'link') })).toHaveAttribute('href', cell(r, 'to'))
      }
    })
    And('the card does not show the notes', () => {
      expect(document.body).not.toHaveTextContent(NOTES)
      expect(screen.queryByText(/notes/i)).not.toBeInTheDocument()
      expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
    })
    When('the user clicks the link {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('link', { name }))
    })
    Then('the system was asked to open {string}', (_ctx, url: string) => {
      expect(backend.state.opened).toEqual([url])
    })
    When('the user goes back to the contacts', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Back to the contacts' }))
    })
    Then('the list holds only {string}', holdsOnly)
    And('the keyboard focus is on the row of {string}', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name: new RegExp(name) })).toHaveFocus()
    })
  })

  Scenario("the card is in the user's language", ({ Given, And, When, Then }) => {
    Given('the contacts sources hold:', hold)
    And(
      'the contact {string} has the job title {string}, the phone {string}, the address {string} and the birthday {string}',
      details,
    )
    And('the user opened the contacts panel in {string}', openPanel)
    When('the user opens the contact {string}', openContact)
    Then('the card shows:', cardShows)
  })

  Scenario('a failing source shows its own message while the others still show', ({ Given, And, When, Then }) => {
    Given('the contacts sources hold:', hold)
    And('the source {string} fails with the code {string}', (_ctx, account: string, code: string) => {
      backend.state.failures.push({ account, error: { code, params: { account } } })
    })
    When('the user opens the contacts panel in {string}', openPanel)
    Then('the alert says {string}', alertSays)
    And('the alert also says {string}', alertSays)
    And('the list holds only {string}', holdsOnly)
  })

  Scenario(
    'a search matching none of the contacts read says so beside a failing source',
    ({ Given, And, When, Then }) => {
      Given('the contacts sources hold:', hold)
      And('the source {string} fails with the code {string}', (_ctx, account: string, code: string) => {
        backend.state.failures.push({ account, error: { code, params: { account } } })
      })
      And('the user opened the contacts panel in {string}', openPanel)
      When('the user searches {string}', async (_ctx, text: string) => {
        await screen.findByRole('list', { name: 'Contacts' })
        await userEvent.type(screen.getByRole('searchbox', { name: 'Search the contacts' }), text)
      })
      Then('the alert says {string}', alertSays)
      And('the panel says {string}', async (_ctx, text: string) => {
        expect(await screen.findByText(text)).toBeVisible()
      })
    },
  )

  Scenario('a contact gone since the listing says so on its card', ({ Given, And, When, Then }) => {
    Given('the contacts sources hold:', hold)
    And('the contact {string} was deleted since', (_ctx, name: string) => {
      held(name).gone = true
    })
    And('the user opened the contacts panel in {string}', openPanel)
    When('the user opens the contact {string}', openContact)
    Then('the alert says {string}', alertSays)
  })

  Scenario('without a contacts source, the panel points to Settings › Contacts', ({ Given, When, Then }) => {
    Given('no contacts source is turned on', () => {
      backend.state.noSource = true
    })
    When('the user opens the contacts panel in {string}', openPanel)
    Then('the panel says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    When('the user clicks {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('Settings › Contacts is opened', () => {
      expect(opened).toBe(1)
    })
  })

  Scenario('sources without contacts say so', ({ Given, When, Then }) => {
    Given('the contacts sources hold no contact', () => {
      backend.state.contacts = []
    })
    When('the user opens the contacts panel in {string}', openPanel)
    Then('the panel says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
  })
})
