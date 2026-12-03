import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi, type MockInstance } from 'vitest'
import { ArtifactCard } from '.'

const FOLDER = '/Users/ada/Documents/Kleia'
const SESSION = 'session-1'

type Origin = 'clean' | 'contaminated' | 'unknown'

const backend = vi.hoisted(() => ({
  /** The origin of the page Kleia reports when the viewer opens it. */
  origin: 'clean',
  /** The hosts the page may read from: remembered for it, by path. */
  hosts: new Map<string, string[]>(),
  api: {
    artifactStatus: vi.fn(() => Promise.resolve({ exists: true, size: 2400 })),
    openArtifact: vi.fn(() => Promise.resolve()),
    showArtifactInFolder: vi.fn(() => Promise.resolve()),
    artifactViewToken: vi.fn(() => Promise.resolve('token-1')),
    onArtifactChanged: vi.fn(() => () => undefined),
    /** An opening of the page in the viewer: its session and the page's origin. */
    openPageSession: vi.fn((path: string) =>
      Promise.resolve({ id: 'session-1', name: path.slice(path.lastIndexOf('/') + 1), origin: backend.origin }),
    ),
    /** Kleia's answer to a request of the page: the response, or the host to ask the user about. */
    fetchForPage: vi.fn((_session: string, url: string) => {
      const host = new URL(url).hostname
      const allowed = [...backend.hosts.values()].some((hosts) => hosts.includes(host))
      return Promise.resolve(
        allowed
          ? { ok: true, status: 200, contentType: 'application/json', body: '{"eur": 1.08}' }
          : { ok: false, error: 'artifact.fetch_refused', ask: host },
      )
    }),
    approvePageHost: vi.fn(() => Promise.resolve()),
    pageHosts: vi.fn((path: string) => Promise.resolve(backend.hosts.get(path) ?? [])),
    revokePageHost: vi.fn((path: string, host: string) => {
      backend.hosts.set(
        path,
        (backend.hosts.get(path) ?? []).filter((kept) => kept !== host),
      )
      return Promise.resolve()
    }),
  },
}))

vi.mock('./api/artifacts', () => backend.api)

const feature = await loadFeature('./brokered-request.feature')

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let user: UserEvent
  let frame: HTMLIFrameElement
  let pageWindow: Window
  let posted: MockInstance<Window['postMessage']>
  let path: string

  BeforeEachScenario(() => {
    backend.origin = 'clean'
    backend.hosts.clear()
    vi.clearAllMocks()
    user = userEvent.setup()
  })

  /** Opens the viewer of the page from its card, as the user does. */
  const viewing = async (name: string, origin: Origin, hosts: string[]) => {
    path = `${FOLDER}/${name}`
    backend.origin = origin
    backend.hosts.set(path, hosts)
    render(<ArtifactCard data={{ id: 'a1', path, name, kind: 'page', size: 2400 }} />)
    await user.click(screen.getByRole('button', { name: 'View' }))
    const titled = await screen.findAllByTitle(name)
    const found = titled.find((element): element is HTMLIFrameElement => element instanceof HTMLIFrameElement)
    if (found?.contentWindow == null) {
      throw new Error(`no frame titled ${name}`)
    }
    frame = found
    pageWindow = found.contentWindow
    posted = vi.spyOn(pageWindow, 'postMessage')
  }

  /** A message reaches the viewer's window; jsdom runs no script in the frame, the test posts in its name. */
  const arrives = async (data: unknown, source: Window) => {
    await act(async () => {
      window.dispatchEvent(new MessageEvent('message', { data, source }))
      await Promise.resolve()
    })
  }
  const asks = async (url: string, id: string) => {
    await arrives({ kleia: 'fetch', id, url }, pageWindow)
  }

  /** The deepest element whose text holds every part. */
  const textHolding = (...parts: string[]) =>
    screen.findByText((_content, element) => {
      const holds = (candidate: Element | null) =>
        candidate !== null && parts.every((part) => candidate.textContent.includes(part))
      return holds(element) && ![...(element?.children ?? [])].some((child) => holds(child))
    })

  Scenario(
    'a request of the page is relayed to Kleia and its result posted back to the frame',
    ({ Given, When, Then, And }) => {
      Given(
        'the user is viewing the page {string}, which may read from {string}',
        async (_ctx, name: string, host: string) => {
          await viewing(name, 'clean', [host])
        },
      )
      When('the page asks for {string} as the request {string}', async (_ctx, url: string, id: string) => {
        await asks(url, id)
      })
      Then('Kleia reads {string} for this opening of the page', async (_ctx, url: string) => {
        await waitFor(() => {
          expect(backend.api.fetchForPage).toHaveBeenCalledWith(SESSION, url)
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
    },
  )

  ScenarioOutline('<message> is dropped', ({ Given, When, Then, And }, variables) => {
    Given(
      'the user is viewing the page {string}, whose request to {string} was relayed',
      async (_ctx, name: string, url: string) => {
        await viewing(name, 'clean', [new URL(url).hostname])
        // The bridge is listening: the page's own request goes through, then
        // the count starts again.
        await asks(url, 'q0')
        await waitFor(() => {
          expect(posted).toHaveBeenCalledWith(expect.objectContaining({ kleia: 'fetch-result', id: 'q0' }), '*')
        })
        backend.api.fetchForPage.mockClear()
        posted.mockClear()
      },
    )
    When('<message> arrives', async () => {
      const url = 'https://data.example.com/prices.json'
      switch (variables['message']) {
        case 'a request from another window': {
          const other = document.createElement('iframe')
          document.body.appendChild(other)
          if (other.contentWindow === null) {
            throw new Error('no other window')
          }
          await arrives({ kleia: 'fetch', id: 'q1', url }, other.contentWindow)
          break
        }
        case 'a message of another type':
          await arrives({ kleia: 'navigate', id: 'q1', url }, pageWindow)
          break
        case 'a request whose address is not text':
          await arrives({ kleia: 'fetch', id: 'q1', url: 42 }, pageWindow)
          break
        default:
          throw new Error(`unknown message ${String(variables['message'])}`)
      }
    })
    Then('Kleia reads nothing for the page', async () => {
      // Let any relay the message started settle before saying nothing was asked.
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 20))
      })
      expect(backend.api.fetchForPage).not.toHaveBeenCalled()
    })
    And('the frame receives nothing', () => {
      expect(posted).not.toHaveBeenCalled()
    })
  })

  Scenario('the first request to a host asks the user, naming the page and the host', ({ Given, When, Then, And }) => {
    Given('the user is viewing the page {string}, made in a clean conversation', async (_ctx, name: string) => {
      await viewing(name, 'clean', [])
    })
    When('the page asks for {string} as the request {string}', async (_ctx, url: string, id: string) => {
      await asks(url, id)
    })
    Then('the viewer asks whether {string} may read from {string}', async (_ctx, name: string, host: string) => {
      expect(await textHolding(name, host)).toBeVisible()
    })
    And('the viewer offers {string}, {string} and {string}', (_ctx, remember: string, once: string, refuse: string) => {
      for (const choice of [remember, once, refuse]) {
        expect(screen.getByRole('button', { name: choice })).toBeEnabled()
      }
    })
    And('the frame receives nothing', () => {
      expect(posted).not.toHaveBeenCalled()
    })
  })

  Scenario(
    'a page of a contaminated conversation is never offered "Allow for this page"',
    ({ Given, When, Then, And }) => {
      Given(
        'the user is viewing the page {string}, made in a contaminated conversation',
        async (_ctx, name: string) => {
          await viewing(name, 'contaminated', [])
        },
      )
      When('the page asks for {string} as the request {string}', async (_ctx, url: string, id: string) => {
        await asks(url, id)
      })
      Then('the viewer asks whether {string} may read from {string}', async (_ctx, name: string, host: string) => {
        expect(await textHolding(name, host)).toBeVisible()
      })
      And('the viewer says the page comes from a conversation that read external content', () => {
        expect(screen.getByText(/conversation that read external content/)).toBeVisible()
      })
      And(
        'the viewer offers {string} and {string}, and no {string}',
        (_ctx, once: string, refuse: string, remember: string) => {
          expect(screen.getByRole('button', { name: once })).toBeEnabled()
          expect(screen.getByRole('button', { name: refuse })).toBeEnabled()
          expect(screen.queryByRole('button', { name: remember })).toBeNull()
        },
      )
    },
  )

  Scenario(
    'the viewer lists the hosts the page may read from, and the user revokes one',
    ({ Given, When, Then, And }) => {
      Given(
        'the user is viewing the page {string}, which may read from {string} and {string}',
        async (_ctx, name: string, first: string, second: string) => {
          await viewing(name, 'clean', [first, second])
        },
      )
      When('the user revokes {string}', async (_ctx, host: string) => {
        await user.click(await screen.findByRole('button', { name: `Revoke ${host}` }))
      })
      Then('Kleia no longer lets {string} read from {string}', async (_ctx, name: string, host: string) => {
        await waitFor(() => {
          expect(backend.api.revokePageHost).toHaveBeenCalledWith(`${FOLDER}/${name}`, host)
        })
      })
      And('the viewer says the page can read from {string} only', async (_ctx, host: string) => {
        expect(screen.getByText('This page can read from:')).toBeVisible()
        expect(await screen.findByRole('button', { name: `Revoke ${host}` })).toBeEnabled()
        await waitFor(() => {
          expect(screen.getAllByRole('button', { name: /^Revoke / })).toHaveLength(1)
        })
        expect(frame.isConnected).toBe(true)
      })
    },
  )
})
