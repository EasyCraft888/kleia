import { beforeEach, describe, expect, it, vi } from 'vitest'
import { approvePageDomain, fetchForPage, openPageSession, pageDomains, revokePageDomain } from './artifacts'

const service = vi.hoisted(() => ({
  OpenSession: vi.fn((): Promise<unknown> => Promise.resolve({ id: 's1', name: 'feed.html', origin: 'clean' })),
  Fetch: vi.fn((): Promise<unknown> => Promise.resolve({ ok: true })),
  ApproveDomain: vi.fn(() => Promise.resolve()),
  Domains: vi.fn((): Promise<{ domain: string; scope: string }[] | null> => Promise.resolve(null)),
  RevokeDomain: vi.fn(() => Promise.resolve()),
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
      always: false,
    })
    service.Fetch.mockResolvedValueOnce({
      ok: false,
      error: 'artifact.fetch_refused',
      ask: 'data.a.example',
      domain: 'a.example',
    })
    expect(await fetchForPage('s1', 'https://data.a.example/')).toEqual({
      ok: false,
      error: 'artifact.fetch_refused',
      ask: 'data.a.example',
      domain: 'a.example',
      always: false,
    })
    service.Fetch.mockResolvedValueOnce({
      ok: false,
      error: 'artifact.fetch_refused',
      ask: 'data.a.example',
      domain: 'a.example',
      always: true,
    })
    expect(await fetchForPage('s1', 'https://data.a.example/')).toMatchObject({ domain: 'a.example', always: true })
    // "Don't ask again" is never offered without a domain to name.
    service.Fetch.mockResolvedValueOnce({ ok: false, error: 'artifact.fetch_refused', ask: 'github.io', always: true })
    expect(await fetchForPage('s1', 'https://github.io/')).toEqual({
      ok: false,
      error: 'artifact.fetch_refused',
      ask: 'github.io',
      always: false,
    })
    service.Fetch.mockResolvedValueOnce({ ok: false })
    expect(await fetchForPage('s1', 'https://a.example/')).toEqual({ ok: false, error: 'artifact.fetch_unavailable' })
  })

  it('approves, lists and revokes the domains of an opening', async () => {
    await approvePageDomain('s1', 'data.a.example', 'always')
    expect(service.ApproveDomain).toHaveBeenCalledWith('s1', 'data.a.example', 'always')
    expect(await pageDomains('s1')).toEqual([])
    service.Domains.mockResolvedValueOnce([
      { domain: 'a.example', scope: 'rule' },
      { domain: 'b.example', scope: 'once' },
    ])
    expect(await pageDomains('s1')).toEqual([
      { domain: 'a.example', scope: 'rule' },
      { domain: 'b.example', scope: 'once' },
    ])
    await revokePageDomain('s1', 'a.example')
    expect(service.RevokeDomain).toHaveBeenCalledWith('s1', 'a.example')
  })
})
