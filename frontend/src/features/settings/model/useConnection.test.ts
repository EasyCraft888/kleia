import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useConnection } from './useConnection'

const api = vi.hoisted(() => ({
  connect: vi.fn(),
  discard: vi.fn(() => Promise.resolve()),
}))

vi.mock('../api/settings', () => ({ accountsApi: api }))

const fields = { filled: ['address', 'refreshtoken'], secrets: ['/refreshtoken'] }
const options = { module: 'email', id: 'home', kind: 'gmail', fields, secrets: ['/clientsecret', '/refreshtoken'] }

describe('the connection of an account form', () => {
  it('lets the user pick one of several identities', async () => {
    api.connect.mockReturnValue(
      Object.assign(
        Promise.resolve({
          identities: [
            { address: 'a@gmail.test', config: { address: 'a@gmail.test' } },
            { address: 'b@gmail.test', config: { address: 'b@gmail.test' } },
          ],
        }),
        { cancel: vi.fn() },
      ),
    )
    const apply = vi.fn()
    const { result } = renderHook(() => useConnection(options, apply))
    act(() => {
      result.current.connect({ clientId: 'c1' })
    })
    await waitFor(() => {
      expect(result.current.identities).toHaveLength(2)
    })
    expect(result.current.signedIn).toBe(false)
    expect(apply).not.toHaveBeenCalled()
    let picked: Record<string, unknown> = {}
    act(() => {
      picked = result.current.choose(1, { clientId: 'c1' })
    })
    expect(picked).toEqual({ clientId: 'c1', address: 'b@gmail.test' })
    expect(result.current.signedIn).toBe(true)
    expect(result.current.chosen).toBe(1)
  })

  it('cancels the sign-in in progress when the form closes', () => {
    const cancel = vi.fn()
    api.connect.mockReturnValue(Object.assign(new Promise(() => undefined), { cancel }))
    const { result, unmount } = renderHook(() => useConnection(options, vi.fn()))
    act(() => {
      result.current.connect({ clientId: 'c1' })
    })
    expect(result.current.connecting).toBe(true)
    unmount()
    expect(cancel).toHaveBeenCalled()
  })

  it('a changed client of an account signed in before clears its address', () => {
    const stored = { config: { clientId: 'c1', address: 'a@gmail.test' }, secrets: { '/refreshtoken': true } }
    const { result } = renderHook(() => useConnection({ ...options, stored }, vi.fn()))
    expect(result.current.signedIn).toBe(true)
    expect(result.current.signedInBefore).toBe(true)
    let next: unknown
    act(() => {
      next = result.current.changed({ clientId: 'c2', address: 'a@gmail.test' })
    })
    expect(next).toEqual({ clientId: 'c2' })
    expect(result.current.signedIn).toBe(false)
  })

  it('a kind without a connect step is always ready', () => {
    const { result } = renderHook(() => useConnection({ ...options, fields: undefined }, vi.fn()))
    expect(result.current.connectable).toBe(false)
    expect(result.current.signedIn).toBe(true)
    expect(result.current.changed({ a: 1 })).toEqual({ a: 1 })
  })
})
