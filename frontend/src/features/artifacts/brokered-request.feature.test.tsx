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
  /** The hosts Kleia lets the page read from, by path. */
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
    approvePageDomain: vi.fn(() => Promise.resolve()),
    pageDomains: vi.fn(() => Promise.resolve([])),
    revokePageDomain: vi.fn(() => Promise.resolve()),
  },
}))

vi.mock('./api/artifacts', () => backend.api)

const feature = await loadFeature('./brokered-request.feature')

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let user: UserEvent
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
})
