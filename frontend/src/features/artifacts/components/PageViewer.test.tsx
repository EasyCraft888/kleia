import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi, type MockInstance } from 'vitest'
import { PageViewer } from './PageViewer'

const PATH = '/Users/ada/Documents/Kleia/feed.html'
const URL_ASKED = 'https://data.example.com/prices.json'

const backend = vi.hoisted(() => ({
  origin: 'clean',
  /** The domains allowed, this time or by a rule. */
  allowed: new Set<string>(),
  domains: [] as { domain: string; scope: 'rule' | 'once' }[],
  api: {
    openPageSession: vi.fn(() => Promise.resolve({ id: 's1', name: 'feed.html', origin: backend.origin })),
    fetchForPage: vi.fn((_session: string, url: string) => {
      const host = new URL(url).hostname
      const domain = host.split('.').slice(-2).join('.')
      return Promise.resolve(
        backend.allowed.has(domain)
          ? { ok: true, status: 200, contentType: 'image/png', body: 'iVBO', encoding: 'base64' }
          : { ok: false, error: 'artifact.fetch_refused', ask: host, domain, always: backend.origin === 'clean' },
      )
    }),
    approvePageDomain: vi.fn((_session: string, host: string, scope: 'once' | 'always') => {
      const domain = host.split('.').slice(-2).join('.')
      backend.allowed.add(domain)
      backend.domains.push({ domain, scope: scope === 'always' ? 'rule' : 'once' })
      return Promise.resolve()
    }),
    pageDomains: vi.fn(() => Promise.resolve([...backend.domains])),
    revokePageDomain: vi.fn(() => Promise.resolve()),
  },
}))

vi.mock('../api/artifacts', () => backend.api)

describe('PageViewer', () => {
  let pageWindow: Window
  let posted: MockInstance<Window['postMessage']>

  beforeEach(() => {
    backend.origin = 'clean'
    backend.allowed.clear()
    backend.domains.length = 0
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

  it('allows a domain this time, retries the request and posts its result, base64 kept', async () => {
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
    expect(backend.api.approvePageDomain).toHaveBeenCalledWith('s1', 'data.example.com', 'once')
    expect(screen.queryByRole('button', { name: 'Refuse' })).toBeNull()
    expect(await screen.findByRole('button', { name: 'Revoke example.com' })).toBeEnabled()
    expect(screen.getByTitle('Allowed this time')).toBeVisible()
  })

  it('asks once about the domain of several hosts, and a rule lists it', async () => {
    const user = userEvent.setup()
    await viewing()
    await asks('q1')
    await asks('q2', 'https://api.example.com/rates.json')
    await user.click(await screen.findByRole('button', { name: 'Allow example.com, don’t ask again' }))
    await waitFor(() => {
      expect(posted).toHaveBeenCalledTimes(2)
    })
    expect(backend.api.approvePageDomain).toHaveBeenCalledTimes(1)
    expect(backend.api.approvePageDomain).toHaveBeenCalledWith('s1', 'data.example.com', 'always')
    expect(await screen.findByTitle('Allowed by your rules (Settings › Permissions)')).toBeVisible()
  })

  it('revokes a domain of the opening', async () => {
    backend.domains.push({ domain: 'example.com', scope: 'rule' })
    const user = userEvent.setup()
    await viewing()
    await user.click(await screen.findByRole('button', { name: 'Revoke example.com' }))
    await waitFor(() => {
      expect(backend.api.revokePageDomain).toHaveBeenCalledWith('s1', 'example.com')
    })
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
    expect(backend.api.approvePageDomain).not.toHaveBeenCalled()
    expect(backend.api.openPageSession).toHaveBeenCalledTimes(1)
  })

  it('says a page of unknown origin is never offered "don’t ask again"', async () => {
    backend.origin = 'unknown'
    await viewing()
    await asks('q1')
    expect(await screen.findByText(/Kleia does not know where this page comes from/)).toBeVisible()
    expect(screen.queryByRole('button', { name: /don’t ask again/ })).toBeNull()
  })

  it('posts unavailable when Kleia cannot open the page, and opens it again on the next request', async () => {
    // Opening the viewer, then the first request, fail to open the page.
    backend.api.openPageSession.mockRejectedValueOnce(new Error('gone')).mockRejectedValueOnce(new Error('gone'))
    backend.allowed.add('example.com')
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
