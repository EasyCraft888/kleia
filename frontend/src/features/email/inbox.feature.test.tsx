import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ComponentType } from 'react'
import { expect, vi } from 'vitest'
import { isLocale, type Locale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'

// The JSON of wails.EmailService, as its bindings return it (E10-4).
interface Address {
  name: string
  email: string
}
interface InboxItem {
  id: string
  account: string
  from: Address
  subject: string
  date: string
  seen: boolean
  hasAttachments: boolean
}
interface AccountFailure {
  account: string
  error: { code: string; params: Record<string, string> }
}
interface InboxPage {
  messages: InboxItem[]
  errors: AccountFailure[]
}
interface MessageView {
  id: string
  account: string
  from: Address
  to: Address[]
  cc: Address[]
  subject: string
  date: string
  text: string
  html: string
  truncated: boolean
  attachments: { name: string; contentType: string; size: number }[]
}
// A message of the fixtures, with its flag on the server.
type Fixture = MessageView & { seen: boolean }

// The backend as the bindings see it: the messages of each account, the
// accounts that fail, and the calls received. List merges like email.Inbox.
const backend = vi.hoisted(() => {
  const state = {
    messages: [] as Fixture[],
    failing: new Map<string, string>(),
    refusal: undefined as string | undefined,
    lists: [] as number[],
    gets: [] as string[],
  }
  // A failed binding call, as the Wails runtime rejects it.
  const rejection = (code: string, params: Record<string, string> = {}) => new Error(code, { cause: { code, params } })
  return {
    state,
    service: {
      List: (limit: number): Promise<InboxPage> => {
        state.lists.push(limit)
        if (state.refusal !== undefined) {
          return Promise.reject(rejection(state.refusal))
        }
        const messages = state.messages
          .filter((m) => !state.failing.has(m.account))
          .sort((a, b) => Date.parse(b.date) - Date.parse(a.date))
          .slice(0, limit)
          .map((m) => ({
            id: m.id,
            account: m.account,
            from: m.from,
            subject: m.subject,
            date: m.date,
            seen: m.seen,
            hasAttachments: m.attachments.length > 0,
          }))
        const errors = [...state.failing].map(([account, code]) => ({ account, error: { code, params: { account } } }))
        return Promise.resolve({ messages, errors })
      },
      Get: (id: string): Promise<MessageView> => {
        state.gets.push(id)
        const found = state.messages.find((m) => m.id === id)
        return found === undefined ? Promise.reject(rejection('email.message_not_found')) : Promise.resolve(found)
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/emailservice', () => backend.service)

// The email feature is delivered by E10-4: until its index exists, loading
// it fails inside the step that opens the panel, not when this file loads.
interface EmailFeature {
  InboxPanel: ComponentType
}
async function emailFeature(): Promise<EmailFeature> {
  const index = './index'
  try {
    return (await import(/* @vite-ignore */ index)) as EmailFeature
  } catch (cause) {
    throw new Error('features/email/index.ts with export InboxPanel: not delivered (E10-4)', { cause })
  }
}

const feature = await loadFeature('./inbox.feature')

// The frame's Content-Security-Policy and title, as ADR 0022 sets them.
const FRAME_TITLE = 'Message content'

function locale(value: unknown): Locale {
  const text = String(value)
  if (!isLocale(text)) {
    throw new Error(`unknown locale ${text}`)
  }
  return text
}

/** "Bob <bob@work.test>" → its address. */
function address(text: string): Address {
  const m = /^(.*?)\s*<([^>]+)>$/.exec(text)
  return m === null ? { name: '', email: text } : { name: m[1] ?? '', email: m[2] ?? '' }
}

const slug = (subject: string) => subject.toLowerCase().replace(/[^a-z0-9]+/g, '-')

function message(account: string, from: string, subject: string, date: string, seen: boolean): Fixture {
  return {
    id: `${account}:${slug(subject)}`,
    account,
    from: address(from),
    to: [address('Alice <alice@example.test>')],
    cc: [],
    subject,
    date,
    text: 'Hello Alice.',
    html: '',
    truncated: false,
    attachments: [],
    seen,
  }
}

function find(subject: string): MessageView {
  const m = backend.state.messages.find((x) => x.subject === subject)
  if (m === undefined) {
    throw new Error(`no message "${subject}" in the fixtures`)
  }
  return m
}

const text = (el: Element) => el.textContent.replace(/\s+/g, ' ').trim()

async function inboxItems(): Promise<HTMLElement[]> {
  return screen.findAllByRole('listitem')
}

async function expectInbox(table: Record<string, string>[]) {
  await waitFor(async () => {
    const items = await inboxItems()
    expect(items.map(text)).toHaveLength(table.length)
  })
  const items = await inboxItems()
  table.forEach((row, i) => {
    const item = items[i]
    expect(item, `row ${String(i + 1)}`).toBeDefined()
    if (item === undefined) {
      return
    }
    for (const key of ['account', 'from', 'subject']) {
      expect(text(item), `row ${String(i + 1)} ${key}`).toContain(String(row[key]))
    }
    const mark = within(item).queryByText('Unread') ?? within(item).queryByLabelText('Unread')
    if (row['unread'] === 'yes') {
      expect(mark, `row ${String(i + 1)} is marked Unread`).not.toBeNull()
    } else {
      expect(mark, `row ${String(i + 1)} is not marked Unread`).toBeNull()
    }
  })
}

async function frame(): Promise<HTMLIFrameElement> {
  const el = await screen.findByTitle(FRAME_TITLE)
  if (!(el instanceof HTMLIFrameElement)) {
    throw new Error(`"${FRAME_TITLE}" is a ${el.tagName}, not a frame`)
  }
  return el
}

/** The document the frame shows, parsed from its srcdoc. */
async function frameDocument(): Promise<Document> {
  const srcdoc = (await frame()).getAttribute('srcdoc') ?? ''
  return new DOMParser().parseFromString(srcdoc, 'text/html')
}

const isData = (url: string) => url.trim().toLowerCase().startsWith('data:')
const isCSP = (el: Element) => el.getAttribute('http-equiv')?.toLowerCase() === 'content-security-policy'
const elements = (doc: Document) => [...doc.querySelectorAll('*')]

// What the hostile fixture must not keep, by name in the feature.
const forbidden: Record<string, (doc: Document, srcdoc: string) => string[]> = {
  script: (doc) => [...doc.querySelectorAll('script')].map((s) => s.outerHTML),
  'event handler': (doc) =>
    elements(doc).flatMap((el) =>
      [...el.attributes].filter((a) => a.name.toLowerCase().startsWith('on')).map((a) => `${el.tagName} ${a.name}`),
    ),
  'meta refresh': (doc) =>
    [...doc.querySelectorAll('meta[http-equiv]')].filter((m) => !isCSP(m)).map((m) => m.outerHTML),
  base: (doc) => [...doc.querySelectorAll('base')].map((b) => b.outerHTML),
  'remote image': (doc) =>
    elements(doc).flatMap((el) =>
      ['src', 'srcset', 'background', 'poster']
        .map((name) => el.getAttribute(name))
        .filter((v): v is string => v !== null && !isData(v))
        .map((v) => `${el.tagName} ${v}`),
    ),
  'cid source': (_doc, srcdoc) => (/cid:/i.test(srcdoc) ? ['cid:'] : []),
  'remote CSS url()': (doc) => {
    const styles = [
      ...[...doc.querySelectorAll('style')].map((s) => s.textContent),
      ...elements(doc).map((el) => el.getAttribute('style') ?? ''),
    ]
    return styles.flatMap((css) =>
      [...css.matchAll(/url\(\s*['"]?([^'")]*)/gi)].map((m) => m[1] ?? '').filter((u) => !isData(u)),
    )
  },
  'link address': (doc) =>
    elements(doc).flatMap((el) =>
      ['href', 'xlink:href', 'action', 'formaction']
        .filter((name) => el.hasAttribute(name))
        .map((name) => `${el.tagName} ${name}`),
    ),
}

describeFeature(feature, ({ Background, Scenario }) => {
  const open = async (_ctx: unknown, lng: string) => {
    const { InboxPanel } = await emailFeature()
    renderInLocale(<InboxPanel />, locale(lng))
    await waitFor(() => {
      expect(backend.state.lists.length).toBeGreaterThan(0)
    })
  }
  const openMessage = async (_ctx: unknown, subject: string) => {
    await userEvent.click(await screen.findByRole('button', { name: new RegExp(subject) }))
  }
  const click = async (_ctx: unknown, name: string) => {
    await userEvent.click(await screen.findByRole('button', { name }))
  }
  const inbox = async (_ctx: unknown, table: Record<string, string>[]) => {
    await expectInbox(table)
  }
  const frameShows = async (_ctx: unknown, shown: string) => {
    expect(text((await frameDocument()).body)).toContain(shown)
  }
  const failing = (_ctx: unknown, account: string, code: string) => {
    backend.state.failing.set(account, code)
  }
  const noMessage = () => {
    expect(screen.queryAllByRole('listitem')).toHaveLength(0)
  }

  Background(({ Given, And }) => {
    const holds = (_ctx: unknown, account: string, table: Record<string, string>[]) => {
      for (const row of table) {
        backend.state.messages.push(
          message(account, String(row['from']), String(row['subject']), String(row['date']), row['seen'] === 'yes'),
        )
      }
    }
    Given('the account {string} holds:', (ctx, account: string, table: Record<string, string>[]) => {
      backend.state.messages = []
      backend.state.failing = new Map()
      backend.state.refusal = undefined
      backend.state.lists = []
      backend.state.gets = []
      holds(ctx, account, table)
    })
    And('the account {string} holds:', holds)
  })

  Scenario(
    'the inbox lists the messages of every account, newest first, with their account and unread mark',
    ({ When, Then, And }) => {
      When('I open the email panel in {string}', open)
      Then('the backend is asked for {int} messages', (_ctx, n: number) => {
        expect(backend.state.lists).toEqual([n])
      })
      And('the inbox lists, in order:', inbox)
    },
  )

  Scenario(
    'opening an HTML message shows its headers and attachments, and its body in a sandboxed frame',
    ({ Given, And, When, Then }) => {
      Given(
        'the message {string} is sent to {string} with {string} attached and the HTML body:',
        (_ctx, subject: string, to: string, attachment: string, html: string) => {
          const m = find(subject)
          m.to = [address(to)]
          m.html = html
          m.attachments = [{ name: attachment, contentType: 'application/pdf', size: 1024 }]
        },
      )
      And('I opened the email panel in {string}', open)
      When('I open the message {string}', openMessage)
      Then('the backend is asked for the message by the id the inbox gave it', async () => {
        await waitFor(() => {
          expect(backend.state.gets).toEqual([find('Quarterly report').id])
        })
      })
      And(
        'the reading view shows the subject {string}, the sender {string} and the recipient {string}',
        async (_ctx, subject: string, sender: string, recipient: string) => {
          expect(await screen.findByRole('heading', { name: subject })).toBeVisible()
          expect(screen.getByText(new RegExp(sender.replace(/\./g, '\\.')))).toBeVisible()
          expect(screen.getByText(new RegExp(recipient.replace(/\./g, '\\.')))).toBeVisible()
        },
      )
      And('the attachment {string} is listed', (_ctx, name: string) => {
        expect(screen.getByText(new RegExp(name.replace(/\./g, '\\.')))).toBeVisible()
      })
      And('the body is shown in a frame titled {string} whose sandbox is empty', async (_ctx, title: string) => {
        expect(title).toBe(FRAME_TITLE)
        const el = await frame()
        expect(el.hasAttribute('sandbox')).toBe(true)
        expect(el.getAttribute('sandbox')).toBe('')
      })
      And("the frame's document starts with the policy {string}", async (_ctx, policy: string) => {
        const doc = await frameDocument()
        const first = doc.head.firstElementChild
        expect(first?.tagName, 'first element of the head').toBe('META')
        expect(first !== null && isCSP(first), 'the first meta is the Content-Security-Policy').toBe(true)
        const content = (first?.getAttribute('content') ?? '').replace(/\s+/g, ' ').trim().replace(/;$/, '')
        expect(content).toBe(policy)
        expect(content).not.toContain('https:')
      })
      And('the frame shows {string}', frameShows)
      And('the reading view says {string}', (_ctx, line: string) => {
        expect(screen.getByText(line)).toBeVisible()
      })
    },
  )

  Scenario('a hostile HTML message loses every active and remote part', ({ Given, And, When, Then }) => {
    Given('the message {string} has the HTML body:', (_ctx, subject: string, html: string) => {
      find(subject).html = html
    })
    And('I opened the email panel in {string}', open)
    When('I open the message {string}', openMessage)
    Then("the frame's content holds none of:", async (_ctx, table: Record<string, string>[]) => {
      const srcdoc = (await frame()).getAttribute('srcdoc') ?? ''
      const doc = new DOMParser().parseFromString(srcdoc, 'text/html')
      // The policy itself is the frame's, not the message's.
      doc.querySelectorAll('meta').forEach((m) => {
        if (isCSP(m)) {
          m.remove()
        }
      })
      const kept: Record<string, string[]> = {}
      for (const row of table) {
        const part = String(row['part'])
        const check = forbidden[part]
        expect(check, `a check for "${part}"`).toBeDefined()
        const found = check?.(doc, doc.documentElement.outerHTML) ?? []
        if (found.length > 0) {
          kept[part] = found
        }
      }
      expect(kept, 'what the sanitizer kept').toEqual({})
    })
    And('the frame shows {string}', frameShows)
    And('the frame keeps the inline image {string}', async (_ctx, alt: string) => {
      const img = (await frameDocument()).querySelector(`img[alt="${alt}"]`)
      expect(img, `the image "${alt}"`).not.toBeNull()
      expect(isData(img?.getAttribute('src') ?? '')).toBe(true)
    })
    And(
      'the link {string} is inert and shows its address {string} as its title',
      async (_ctx, name: string, url: string) => {
        const doc = await frameDocument()
        const link = [...doc.querySelectorAll('a')].find((a) => text(a) === name)
        expect(link, `the link "${name}"`).toBeDefined()
        expect(link?.hasAttribute('href')).toBe(false)
        expect(link?.getAttribute('title')).toBe(url)
      },
    )
  })

  Scenario('a message without HTML shows its text as plain text, outside any frame', ({ Given, And, When, Then }) => {
    Given('the message {string} has no HTML and the text {string}', (_ctx, subject: string, body: string) => {
      const m = find(subject)
      m.html = ''
      m.text = body
    })
    And('I opened the email panel in {string}', open)
    When('I open the message {string}', openMessage)
    Then('the reading view shows the text {string}', async (_ctx, body: string) => {
      expect(await screen.findByText(body)).toBeVisible()
    })
    And('no frame titled {string} is shown', (_ctx, title: string) => {
      expect(screen.queryByTitle(title)).toBeNull()
    })
  })

  Scenario('going back from a message returns to the inbox', ({ Given, And, When, Then }) => {
    Given('I opened the email panel in {string}', open)
    And('I opened the message {string}', async (ctx, subject: string) => {
      await openMessage(ctx, subject)
      expect(await screen.findByRole('heading', { name: subject })).toBeVisible()
    })
    When('I click {string}', click)
    Then('the inbox lists, in order:', inbox)
  })

  Scenario('refreshing reloads the inbox', ({ Given, And, When, Then }) => {
    Given('I opened the email panel in {string}', async (ctx, lng: string) => {
      await open(ctx, lng)
      await inboxItems()
    })
    And(
      'a new message {string} from {string} arrives on {string} at {string}, unread',
      (_ctx, subject: string, from: string, account: string, date: string) => {
        backend.state.messages.push(message(account, from, subject, date, false))
      },
    )
    When('I click {string}', click)
    Then('the backend was asked for the inbox {int} times', async (_ctx, n: number) => {
      await waitFor(() => {
        expect(backend.state.lists).toHaveLength(n)
      })
    })
    And('the inbox lists, in order:', inbox)
  })

  Scenario('without any configured account, the panel points to the user guide', ({ Given, When, Then, And }) => {
    Given('the backend refuses the inbox with the code {string}', (_ctx, code: string) => {
      backend.state.refusal = code
    })
    When('I open the email panel in {string}', open)
    Then(
      'the panel says {string} and names the user guide page {string}',
      async (_ctx, empty: string, page: string) => {
        expect(await screen.findByText(new RegExp(empty))).toBeVisible()
        expect(screen.getByText(new RegExp(page))).toBeVisible()
      },
    )
    And('no message is listed', noMessage)
  })

  Scenario(
    'an account that does not answer is named in a banner, the others are listed',
    ({ Given, When, Then, And }) => {
      Given('the account {string} does not answer, with the code {string}', failing)
      When('I open the email panel in {string}', open)
      Then('a banner names the account {string}', async (_ctx, account: string) => {
        expect(text(await screen.findByRole('alert'))).toContain(account)
      })
      And('the inbox lists, in order:', inbox)
    },
  )

  Scenario('when every account fails, an error is shown with a way to refresh', ({ Given, And, When, Then }) => {
    Given('the account {string} does not answer, with the code {string}', failing)
    And('the account {string} does not answer, with the code {string}', failing)
    When('I open the email panel in {string}', open)
    Then('an error is shown, naming the accounts {string} and {string}', async (_ctx, a: string, b: string) => {
      const alert = text(await screen.findByRole('alert'))
      expect(alert).toContain(a)
      expect(alert).toContain(b)
    })
    And('no message is listed', noMessage)
    And('{string} is offered', (_ctx, name: string) => {
      expect(screen.getByRole('button', { name })).toBeEnabled()
    })
  })
})
