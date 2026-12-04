import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi, type MockInstance } from 'vitest'
import { ArtifactCard } from '.'

const FOLDER = '/Users/ada/Documents/Kleia'
const SESSION = 'session-1'

type Origin = 'clean' | 'contaminated' | 'unknown'

/** Where a domain the page may read from comes from: a rule of the user, or this opening's "Allow this time". */
type Scope = 'rule' | 'once'

const backend = vi.hoisted(() => {
  const state = {
    /** The origin of the page Kleia reports when the viewer opens it. */
    origin: 'clean',
    /** The domains this opening of the page may read from. */
    domains: [] as { domain: string; scope: Scope }[],
    /** The user's rule on artifact.fetch confirms: Kleia never offers "don't ask again". */
    confirming: false,
  }
  /** Hosts that are a public suffix: they have no registrable domain. */
  const suffixes = ['github.io', 'co.uk']
  /** The registrable domain of a host, as Kleia names it; the scenarios' hosts are under a two-label domain. */
  const domainOf = (host: string) => host.split('.').slice(-2).join('.')
  const covered = (host: string) => state.domains.some(({ domain }) => host === domain || host.endsWith(`.${domain}`))
  return {
    state,
    api: {
      artifactStatus: vi.fn(() => Promise.resolve({ exists: true, size: 2400 })),
      openArtifact: vi.fn(() => Promise.resolve()),
      showArtifactInFolder: vi.fn(() => Promise.resolve()),
      artifactViewToken: vi.fn(() => Promise.resolve('token-1')),
      onArtifactChanged: vi.fn(() => () => undefined),
      /** An opening of the page in the viewer: its session and the page's origin. */
      openPageSession: vi.fn((path: string) =>
        Promise.resolve({ id: 'session-1', name: path.slice(path.lastIndexOf('/') + 1), origin: state.origin }),
      ),
      /** Kleia's answer to a request of the page: the response, or the host and its domain to ask the user about. */
      fetchForPage: vi.fn((_session: string, url: string) => {
        const host = new URL(url).hostname
        return Promise.resolve(
          covered(host)
            ? { ok: true, status: 200, contentType: 'application/json', body: '{"eur": 1.08}' }
            : suffixes.includes(host)
              ? { ok: false, error: 'artifact.fetch_refused', ask: host, always: false }
              : {
                  ok: false,
                  error: 'artifact.fetch_refused',
                  ask: host,
                  domain: domainOf(host),
                  always: state.origin === 'clean' && !state.confirming,
                },
        )
      }),
      /** The user's answer: "once" for this opening, "always" saves a rule for the host's domain. */
      approvePageDomain: vi.fn((_session: string, host: string, scope: 'once' | 'always') => {
        state.domains.push({ domain: domainOf(host), scope: scope === 'always' ? 'rule' : 'once' })
        return Promise.resolve()
      }),
      /** "This page can read from": the domains of the rules that apply to the page, and this opening's. */
      pageDomains: vi.fn(() => Promise.resolve(state.domains.map((entry) => ({ ...entry })))),
      revokePageDomain: vi.fn((_session: string, domain: string) => {
        state.domains = state.domains.filter((entry) => entry.domain !== domain)
        return Promise.resolve()
      }),
    },
  }
})

vi.mock('./api/artifacts', () => backend.api)

const feature = await loadFeature('./approved-domains.feature')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let pageWindow: Window
  let posted: MockInstance<Window['postMessage']>

  BeforeEachScenario(() => {
    backend.state.origin = 'clean'
    backend.state.domains = []
    backend.state.confirming = false
    vi.clearAllMocks()
    user = userEvent.setup()
  })

  /** Opens the viewer of the page from its card, as the user does. */
  const viewing = async (name: string, origin: Origin) => {
    backend.state.origin = origin
    const path = `${FOLDER}/${name}`
    render(<ArtifactCard data={{ id: 'a1', path, name, kind: 'page', size: 2400 }} />)
    await user.click(screen.getByRole('button', { name: 'View' }))
    const titled = await screen.findAllByTitle(name)
    const found = titled.find((element): element is HTMLIFrameElement => element instanceof HTMLIFrameElement)
    if (found?.contentWindow == null) {
      throw new Error(`no frame titled ${name}`)
    }
    pageWindow = found.contentWindow
    posted = vi.spyOn(pageWindow, 'postMessage')
  }

  /** A request of the page reaches the viewer; jsdom runs no script in the frame, the test posts in its name. */
  const asks = async (url: string, id: string) => {
    await act(async () => {
      window.dispatchEvent(new MessageEvent('message', { data: { kleia: 'fetch', id, url }, source: pageWindow }))
      await Promise.resolve()
    })
  }

  /** The deepest element whose text holds every part. */
  const textHolding = (...parts: string[]) =>
    screen.findByText((_content, element) => {
      const holds = (candidate: Element | null) =>
        candidate !== null && parts.every((part) => candidate.textContent.includes(part))
      return holds(element) && ![...(element?.children ?? [])].some((child) => holds(child))
    })

  const viewerAsks = async (_ctx: unknown, name: string, host: string) => {
    expect(await textHolding(name, host)).toBeVisible()
  }

  const canReadFromOnly = async (_ctx: unknown, domain: string) => {
    expect(await screen.findByText('This page can read from:')).toBeVisible()
    expect(await screen.findByRole('button', { name: `Revoke ${domain}` })).toBeEnabled()
    await waitFor(() => {
      expect(screen.getAllByRole('button', { name: /^Revoke / })).toHaveLength(1)
    })
  }

  /** The viewer offers the two answers only, never "don't ask again". */
  const offersOnly = (_ctx: unknown, once: string, refuse: string) => {
    expect(screen.getByRole('button', { name: once })).toBeEnabled()
    expect(screen.getByRole('button', { name: refuse })).toBeEnabled()
    expect(screen.queryByRole('button', { name: /don’t ask again/ })).toBeNull()
  }

  Scenario('a clean page is offered three answers, naming the domain', ({ Given, When, Then, And }) => {
    Given('the user is viewing the page {string}, made in a clean conversation', async (_ctx, name: string) => {
      await viewing(name, 'clean')
    })
    When('the page asks for {string} as the request {string}', async (_ctx, url: string, id: string) => {
      await asks(url, id)
    })
    Then('the viewer asks whether {string} may read from {string}', viewerAsks)
    And('the viewer offers {string}, {string} and {string}', (_ctx, once: string, always: string, refuse: string) => {
      for (const choice of [once, always, refuse]) {
        expect(screen.getByRole('button', { name: choice })).toBeEnabled()
      }
    })
    And('the frame receives nothing', () => {
      expect(posted).not.toHaveBeenCalled()
    })
  })

  Scenario('a page of a contaminated conversation is offered two answers', ({ Given, When, Then, And }) => {
    Given('the user is viewing the page {string}, made in a contaminated conversation', async (_ctx, name: string) => {
      await viewing(name, 'contaminated')
    })
    When('the page asks for {string} as the request {string}', async (_ctx, url: string, id: string) => {
      await asks(url, id)
    })
    Then('the viewer asks whether {string} may read from {string}', viewerAsks)
    And('the viewer says the page comes from a conversation that read external content', () => {
      expect(screen.getByText(/conversation that read external content/)).toBeVisible()
    })
    And('the viewer offers {string} and {string} only', offersOnly)
  })

  Scenario('a host that is a public suffix is not offered "don’t ask again"', ({ Given, When, Then, And }) => {
    Given('the user is viewing the page {string}, made in a clean conversation', async (_ctx, name: string) => {
      await viewing(name, 'clean')
    })
    When('the page asks for {string} as the request {string}', async (_ctx, url: string, id: string) => {
      await asks(url, id)
    })
    Then('the viewer asks whether {string} may read from {string}', viewerAsks)
    And('the viewer offers {string} and {string} only', offersOnly)
  })

  Scenario(
    'under a rule that confirms, a clean page is not offered "don’t ask again"',
    ({ Given, When, Then, And }) => {
      Given(
        'the user is viewing the page {string}, made in a clean conversation, under a rule that confirms',
        async (_ctx, name: string) => {
          backend.state.confirming = true
          await viewing(name, 'clean')
        },
      )
      When('the page asks for {string} as the request {string}', async (_ctx, url: string, id: string) => {
        await asks(url, id)
      })
      Then('the viewer asks whether {string} may read from {string}', viewerAsks)
      And('the viewer offers {string} and {string} only', offersOnly)
    },
  )

  Scenario('"don’t ask again" saves the rule and the request goes on', ({ Given, When, Then, And }) => {
    Given(
      'the viewer asks whether {string} may read from {string} for the request {string}',
      async (_ctx, name: string, host: string, id: string) => {
        await viewing(name, 'clean')
        await asks(`https://${host}/prices.json`, id)
        expect(await textHolding(name, host)).toBeVisible()
      },
    )
    When('the user chooses {string}', async (_ctx, choice: string) => {
      await user.click(screen.getByRole('button', { name: choice }))
    })
    Then('Kleia is told to allow {string} for good', async (_ctx, host: string) => {
      await waitFor(() => {
        expect(backend.api.approvePageDomain).toHaveBeenCalledWith(SESSION, host, 'always')
      })
    })
    And(
      'the frame receives the result of {string}: {int} {string} with {string}',
      async (_ctx, id: string, status: number, contentType: string, body: string) => {
        await waitFor(() => {
          expect(posted).toHaveBeenCalledWith(
            expect.objectContaining({ kleia: 'fetch-result', id, ok: true, status, contentType, body }),
            '*',
          )
        })
      },
    )
    And('the viewer says the page can read from {string} only', canReadFromOnly)
  })

  Scenario(
    '"This page can read from" lists the domains of the rules and this time\'s, and the user revokes one',
    ({ Given, When, Then, And }) => {
      Given(
        'the user is viewing the page {string}, which may read from {string} by a rule and {string} this time',
        async (_ctx, name: string, byRule: string, thisTime: string) => {
          backend.state.domains = [
            { domain: byRule, scope: 'rule' },
            { domain: thisTime, scope: 'once' },
          ]
          await viewing(name, 'clean')
          expect(await screen.findByRole('button', { name: `Revoke ${thisTime}` })).toBeEnabled()
        },
      )
      When('the user revokes {string}', async (_ctx, domain: string) => {
        await user.click(await screen.findByRole('button', { name: `Revoke ${domain}` }))
      })
      Then('Kleia is told to revoke {string} for this opening of the page', async (_ctx, domain: string) => {
        await waitFor(() => {
          expect(backend.api.revokePageDomain).toHaveBeenCalledWith(SESSION, domain)
        })
      })
      And('the viewer says the page can read from {string} only', canReadFromOnly)
    },
  )
})
