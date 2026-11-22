import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { attached, blocked, chipWarning, flagged, toChip, type Chip } from './attachments'
import type { AttachResult } from '../api/chat'
import type { Attachment } from './thread'
import { useAttachments } from './useAttachments'

const api = vi.hoisted(() => {
  const listeners = new Set<(p: { batch: string; names: string[] }) => void>()
  return {
    listeners,
    pickFiles: vi.fn((): Promise<unknown[]> => Promise.resolve([])),
    removeAttachment: vi.fn((): Promise<void> => Promise.resolve()),
    onPicking: (l: (p: { batch: string; names: string[] }) => void) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
  }
})

vi.mock('../api/chat', () => api)

const image: Attachment = { id: 'i', name: 'a.png', mediaType: 'image/png', size: 3, kind: 'image', available: true }
const text: Attachment = { id: 't', name: 'n.md', mediaType: 'text/plain', size: 3, kind: 'text', available: true }

describe('chip warnings', () => {
  it('flags a kind Kleia cannot send yet, then a kind the model cannot read', () => {
    expect(chipWarning(text, ['image'])).toEqual({ reason: 'notSendable' })
    expect(chipWarning(image, [])).toEqual({ reason: 'modelCannotRead', kind: 'image' })
    expect(chipWarning(image, ['image'])).toBeUndefined()
    // Unknown capabilities: no warning, the send still checks.
    expect(chipWarning(image, undefined)).toBeUndefined()
  })

  it('blocks sending while a file loads or a chip is flagged', () => {
    const ready: Chip = { key: '1', state: 'ready', attachment: image }
    const loading: Chip = { key: '2', state: 'loading', name: 'b.png' }
    const refused: Chip = { key: '3', state: 'error', name: 'c', error: { code: 'x', params: {} } }
    expect(blocked([ready, refused], ['image'])).toBe(false)
    expect(blocked([ready, loading], ['image'])).toBe(true)
    expect(flagged([ready, loading], ['image'])).toBe(false)
    expect(blocked([ready], [])).toBe(true)
    expect(attached([loading, ready, refused])).toEqual([image])
  })

  it('maps a result to its chip; an unknown kind shows as a plain file', () => {
    expect(toChip('k', { name: 'z', attachment: { ...image, kind: 'model3d' } })).toEqual({
      key: 'k',
      state: 'ready',
      attachment: { ...image, kind: 'text' },
    })
    const error = { code: 'attachment.unreadable', params: { name: 'z' } } as unknown as NonNullable<AttachResult['error']>
    expect(toChip('k', { name: 'z', error })).toEqual({
      key: 'k',
      state: 'error',
      name: 'z',
      error: { code: 'attachment.unreadable', params: { name: 'z' } },
    })
  })
})

describe('useAttachments', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.listeners.clear()
  })

  it('passes the ids already attached, and ignores a late picking event', async () => {
    api.pickFiles.mockResolvedValueOnce([{ name: 'a.png', attachment: image }])
    const { result } = renderHook(() => useAttachments('c1'))
    act(() => {
      result.current.pick()
    })
    await waitFor(() => {
      expect(result.current.chips).toHaveLength(1)
    })
    act(() => {
      api.listeners.forEach((l) => {
        l({ batch: 'pick-1', names: ['a.png'] })
      })
    })
    expect(result.current.chips).toHaveLength(1)
    act(() => {
      result.current.pick()
    })
    expect(api.pickFiles).toHaveBeenLastCalledWith('pick-2', ['i'])
  })

  it('shows the failure of the dialog and of a removal', async () => {
    api.pickFiles.mockRejectedValueOnce({ code: 'internal' })
    const { result } = renderHook(() => useAttachments('c1'))
    act(() => {
      result.current.pick()
    })
    await waitFor(() => {
      expect(result.current.failure).toEqual({ code: 'internal', params: {} })
    })
    api.pickFiles.mockResolvedValueOnce([{ name: 'a.png', attachment: image }])
    act(() => {
      result.current.pick()
    })
    await waitFor(() => {
      expect(result.current.chips).toHaveLength(1)
    })
    expect(result.current.failure).toBeUndefined()
    api.removeAttachment.mockRejectedValueOnce({ code: 'internal' })
    act(() => {
      result.current.remove(result.current.chips[0]?.key ?? '')
    })
    await waitFor(() => {
      expect(result.current.failure).toBeDefined()
    })
    expect(result.current.chips).toHaveLength(0)
  })

  it('keeps the chips of a failed send, and clears those of a sent one', async () => {
    api.pickFiles.mockResolvedValueOnce([{ name: 'a.png', attachment: image }])
    const { result } = renderHook(() => useAttachments('c1'))
    act(() => {
      result.current.pick()
    })
    await waitFor(() => {
      expect(result.current.chips).toHaveLength(1)
    })
    const deliver = vi.fn(() => Promise.resolve(false))
    await act(async () => {
      result.current.send(deliver)
      await Promise.resolve()
    })
    expect(deliver).toHaveBeenCalledWith([image])
    expect(result.current.chips).toHaveLength(1)
    await act(async () => {
      result.current.send(() => Promise.resolve(true))
      await Promise.resolve()
    })
    expect(result.current.chips).toHaveLength(0)
    expect(api.removeAttachment).not.toHaveBeenCalled()
  })

  it('frees the files held when the scope changes, except those being sent', async () => {
    api.pickFiles.mockResolvedValueOnce([
      { name: 'a.png', attachment: image },
      { name: 'n.md', attachment: text },
    ])
    const { result, rerender, unmount } = renderHook(({ scope }) => useAttachments(scope), { initialProps: { scope: 'c1' } })
    act(() => {
      result.current.pick()
    })
    await waitFor(() => {
      expect(result.current.chips).toHaveLength(2)
    })
    let finish: (sent: boolean) => void = () => undefined
    act(() => {
      result.current.send(
        () =>
          new Promise<boolean>((resolve) => {
            finish = resolve
          }),
      )
    })
    rerender({ scope: 'c2' })
    // Being sent: not freed under the request.
    expect(api.removeAttachment).not.toHaveBeenCalled()
    expect(result.current.chips).toHaveLength(0)
    // Refused after the user left: freed then.
    await act(async () => {
      finish(false)
      await Promise.resolve()
    })
    expect(api.removeAttachment.mock.calls).toEqual([
      ['i', 'a.png'],
      ['t', 'n.md'],
    ])
    // A pick that ends after the user left is freed, never shown.
    let picked: (r: unknown[]) => void = () => undefined
    api.pickFiles.mockReturnValueOnce(
      new Promise((resolve) => {
        picked = resolve
      }),
    )
    act(() => {
      result.current.pick()
    })
    expect(result.current.picking).toBe(true)
    rerender({ scope: 'c3' })
    await act(async () => {
      picked([{ name: 'a.png', attachment: image }])
      await Promise.resolve()
    })
    expect(result.current.chips).toHaveLength(0)
    expect(api.removeAttachment).toHaveBeenLastCalledWith('i', 'a.png')
    unmount()
  })
})
