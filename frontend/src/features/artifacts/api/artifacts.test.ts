import { beforeEach, describe, expect, it, vi } from 'vitest'
import { approvePageHost, fetchForPage, openPageSession, pageHosts, revokePageHost } from './artifacts'

const service = vi.hoisted(() => ({
  OpenSession: vi.fn((): Promise<unknown> => Promise.resolve({ id: 's1', name: 'feed.html', origin: 'clean' })),
  Fetch: vi.fn((): Promise<unknown> => Promise.resolve({ ok: true })),
  ApproveHost: vi.fn(() => Promise.resolve()),
  Hosts: vi.fn((): Promise<string[] | null> => Promise.resolve(null)),
  RevokeHost: vi.fn(() => Promise.resolve()),
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/artifactservice', () => service)
vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn() } }))

describe('the brokered requests of a page', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('reads the origin of an opening, an unexpected one as unknown', async () => {
    expect(await openPageSession('/p/feed.html')).toEqual({ id: 's1', name: 'feed.html', origin: 'clean' })
    service.OpenSession.mockResolvedValueOnce({ id: 's2', name: 'feed.html', origin: 'trusted' })
    expect((await openPageSession('/p/feed.html')).origin).toBe('unknown')
  })

  it('maps the answers of Kleia', async () => {
    service.Fetch.mockResolvedValueOnce({ ok: true, status: 200, contentType: 'text/plain', body: 'hi' })
    expect(await fetchForPage('s1', 'https://a.example/')).toEqual({
      ok: true,
      status: 200,
      contentType: 'text/plain',
      body: 'hi',
    })
    service.Fetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      contentType: 'image/png',
      body: 'iVBO',
      encoding: 'base64',
    })
    expect(await fetchForPage('s1', 'https://a.example/')).toMatchObject({ encoding: 'base64' })
    // An empty body is omitted by Kleia.
    expect(await fetchForPage('s1', 'https://a.example/')).toEqual({ ok: true, status: 0, contentType: '', body: '' })
    service.Fetch.mockResolvedValueOnce({ ok: false, error: 'artifact.fetch_refused', ask: 'a.example' })
    expect(await fetchForPage('s1', 'https://a.example/')).toEqual({
      ok: false,
      error: 'artifact.fetch_refused',
      ask: 'a.example',
    })
    service.Fetch.mockResolvedValueOnce({ ok: false })
    expect(await fetchForPage('s1', 'https://a.example/')).toEqual({ ok: false, error: 'artifact.fetch_unavailable' })
  })

  it('approves, lists and revokes the hosts of a page', async () => {
    await approvePageHost('s1', 'a.example', true)
    expect(service.ApproveHost).toHaveBeenCalledWith('s1', 'a.example', true)
    expect(await pageHosts('/p/feed.html')).toEqual([])
    service.Hosts.mockResolvedValueOnce(['a.example'])
    expect(await pageHosts('/p/feed.html')).toEqual(['a.example'])
    await revokePageHost('/p/feed.html', 'a.example')
    expect(service.RevokeHost).toHaveBeenCalledWith('/p/feed.html', 'a.example')
  })
})
