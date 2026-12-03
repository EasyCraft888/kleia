import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi, type MockInstance } from 'vitest'
import { PageViewer } from './PageViewer'

const PATH = '/Users/ada/Documents/Kleia/feed.html'
const URL_ASKED = 'https://data.example.com/prices.json'

const backend = vi.hoisted(() => ({
  origin: 'clean',
  /** The hosts allowed, this time or for the page. */
  allowed: new Set<string>(),
  remembered: [] as string[],
  api: {
    openPageSession: vi.fn(() => Promise.resolve({ id: 's1', name: 'feed.html', origin: backend.origin })),
    fetchForPage: vi.fn((_session: string, url: string) => {
      const host = new URL(url).hostname
      return Promise.resolve(
        backend.allowed.has(host)
          ? { ok: true, status: 200, contentType: 'image/png', body: 'iVBO', encoding: 'base64' }
          : { ok: false, error: 'artifact.fetch_refused', ask: host },
      )
    }),
    approvePageHost: vi.fn((_session: string, host: string, remember: boolean) => {
      backend.allowed.add(host)
      if (remember) {
        backend.remembered.push(host)
      }
      return Promise.resolve()
    }),
    pageHosts: vi.fn(() => Promise.resolve([...backend.remembered])),
    revokePageHost: vi.fn(() => Promise.resolve()),
  },
}))

vi.mock('../api/artifacts', () => backend.api)

describe('PageViewer', () => {
  let pageWindow: Window
  let posted: MockInstance<Window['postMessage']>

  beforeEach(() => {
    backend.origin = 'clean'
    backend.allowed.clear()
    backend.remembered.length = 0
    vi.clearAllMocks()
  })

  const viewing = async () => {
    render(<PageViewer path={PATH} name="feed.html" token="t1" onClose={() => undefined} />)
    const frame = (await screen.findAllByTitle('feed.html')).find(
      (element): element is HTMLIFrameElement => element instanceof HTMLIFrameElement,
    )
    if (frame?.contentWindow == null) {
      throw new Error('no frame')
    }
    pageWindow = frame.contentWindow
    posted = vi.spyOn(pageWindow, 'postMessage')
  }

  const asks = async (id: string, url = URL_ASKED) => {
    await act(async () => {
      window.dispatchEvent(new MessageEvent('message', { data: { kleia: 'fetch', id, url }, source: pageWindow }))
      await Promise.resolve()
    })
  }

  it('allows a host this time, retries the request and posts its result, base64 kept', async () => {
    const user = userEvent.setup()
    await viewing()
    await asks('q1')
    await user.click(await screen.findByRole('button', { name: 'Allow this time' }))
    await waitFor(() => {
      expect(posted).toHaveBeenCalledWith(
        {
          kleia: 'fetch-result',
          id: 'q1',
          ok: true,
          status: 200,
          contentType: 'image/png',
          body: 'iVBO',
          encoding: 'base64',
        },
        '*',
      )
    })
    expect(backend.api.approvePageHost).toHaveBeenCalledWith('s1', 'data.example.com', false)
    expect(screen.queryByRole('button', { name: 'Refuse' })).toBeNull()
    expect(screen.queryByText('This page can read from:')).toBeNull()
  })

  it('remembers a host for the page and lists it', async () => {
    const user = userEvent.setup()
    await viewing()
    await asks('q1')
    await user.click(await screen.findByRole('button', { name: 'Allow for this page' }))
    expect(await screen.findByRole('button', { name: 'Revoke data.example.com' })).toBeEnabled()
    expect(backend.api.approvePageHost).toHaveBeenCalledWith('s1', 'data.example.com', true)
  })

  it('refuses a host: every waiting request is refused, and the opening does not ask again', async () => {
    const user = userEvent.setup()
    await viewing()
    await asks('q1')
    await asks('q2')
    await user.click(await screen.findByRole('button', { name: 'Refuse' }))
    await waitFor(() => {
      expect(posted).toHaveBeenCalledTimes(2)
    })
    for (const id of ['q1', 'q2']) {
      expect(posted).toHaveBeenCalledWith(
        { kleia: 'fetch-result', id, ok: false, error: 'artifact.fetch_refused' },
        '*',
      )
    }
    await asks('q3')
    await waitFor(() => {
      expect(posted).toHaveBeenCalledWith(
        { kleia: 'fetch-result', id: 'q3', ok: false, error: 'artifact.fetch_refused' },
        '*',
      )
    })
    expect(screen.queryByRole('button', { name: 'Refuse' })).toBeNull()
    expect(backend.api.approvePageHost).not.toHaveBeenCalled()
    expect(backend.api.openPageSession).toHaveBeenCalledTimes(1)
  })

  it('says a page of unknown origin is not remembered', async () => {
    backend.origin = 'unknown'
    await viewing()
    await asks('q1')
    expect(await screen.findByText(/Kleia does not know where this page comes from/)).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Allow for this page' })).toBeNull()
  })

  it('posts unavailable when Kleia cannot open the page, and opens it again on the next request', async () => {
    backend.api.openPageSession.mockRejectedValueOnce(new Error('gone'))
    backend.allowed.add('data.example.com')
    await viewing()
    await asks('q1')
    await waitFor(() => {
      expect(posted).toHaveBeenCalledWith(
        { kleia: 'fetch-result', id: 'q1', ok: false, error: 'artifact.fetch_unavailable' },
        '*',
      )
    })
    await asks('q2')
    await waitFor(() => {
      expect(posted).toHaveBeenCalledWith(expect.objectContaining({ id: 'q2', ok: true }), '*')
    })
  })

  it('drops a request whose id or address is out of bounds', async () => {
    await viewing()
    await asks('', URL_ASKED)
    await asks('q1', `https://data.example.com/${'a'.repeat(5000)}`)
    await act(async () => {
      window.dispatchEvent(new MessageEvent('message', { data: null, source: pageWindow }))
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
    expect(backend.api.fetchForPage).not.toHaveBeenCalled()
  })
})
