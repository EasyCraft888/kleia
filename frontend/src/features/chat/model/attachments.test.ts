import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  attached,
  blocked,
  chipWarning,
  flagged,
  readNatively,
  toChip,
  toRef,
  undecided,
  untranscribed,
  withRefusal,
  type Chip,
  type TranscriptionStep,
} from './attachments'
import type { AttachResult } from '../api/chat'
import type { Attachment } from './thread'
import { useAttachments } from './useAttachments'

const api = vi.hoisted(() => {
  const listeners = new Set<(p: { batch: string; names: string[] }) => void>()
  const drops = new Set<(d: { drop: string; names: string[] }) => void>()
  return {
    listeners,
    drops,
    attachDropped: vi.fn((): Promise<unknown[]> => Promise.resolve([])),
    onDropped: (l: (d: { drop: string; names: string[] }) => void) => {
      drops.add(l)
      return () => drops.delete(l)
    },
    pickFiles: vi.fn((): Promise<unknown[]> => Promise.resolve([])),
    removeAttachment: vi.fn((): Promise<void> => Promise.resolve()),
    onPicking: (l: (p: { batch: string; names: string[] }) => void) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    onSummary: () => () => undefined,
    estimateSummary: vi.fn(),
    summarize: vi.fn(),
    cancelSummary: vi.fn(),
  }
})

vi.mock('../api/chat', () => api)

const image: Attachment = { id: 'i', name: 'a.png', mediaType: 'image/png', size: 3, kind: 'image', available: true }
const text: Attachment = { id: 't', name: 'n.md', mediaType: 'text/plain', size: 3, kind: 'text', available: true }
const pdf: Attachment = { id: 'p', name: 'r.pdf', mediaType: 'application/pdf', size: 3, kind: 'pdf', available: true }
const office: Attachment = {
  id: 'o',
  name: 'l.docx',
  mediaType: 'application/octet-stream',
  size: 3,
  kind: 'office',
  available: true,
}
const audio: Attachment = { id: 'a', name: 'm.mp3', mediaType: 'audio/mpeg', size: 3, kind: 'audio', available: true }
const overflow = { size: 3000, limit: 1024, lines: 300, keptLines: 102 }

describe('chip warnings', () => {
  it('flags a kind the model cannot read; an audio is sent as its transcript', () => {
    expect(chipWarning(audio, [])).toBeUndefined()
    // Every model reads a text file (E17-9), a PDF with text (E17-10) and an
    // Office document (E17-11).
    expect(chipWarning(office, [])).toBeUndefined()
    expect(chipWarning(text, [])).toBeUndefined()
    expect(chipWarning(pdf, [])).toBeUndefined()
    // A PDF without text, for a model that only reads its text.
    expect(chipWarning({ ...pdf, noText: true }, [])).toEqual({ reason: 'noText' })
    expect(chipWarning({ ...pdf, noText: true }, ['pdf'])).toBeUndefined()
    expect(chipWarning({ ...pdf, noText: true }, undefined)).toBeUndefined()
    expect(chipWarning(image, [])).toEqual({ reason: 'modelCannotRead', kind: 'image' })
    expect(chipWarning(image, ['image'])).toBeUndefined()
    // Unknown capabilities: no warning, the send still checks.
    expect(chipWarning(image, undefined)).toBeUndefined()
  })

  it('waits for the transcript of an audio or a video', () => {
    const chip = (transcription?: TranscriptionStep): Chip =>
      transcription === undefined
        ? { key: '1', state: 'ready', attachment: audio }
        : { key: '1', state: 'ready', attachment: audio, transcription }
    expect(blocked([chip()], [])).toBe(true)
    expect(blocked([chip({ step: 'running', percent: 40 })], [])).toBe(true)
    expect(blocked([chip({ step: 'failed', error: { code: 'transcription.not_configured', params: {} } })], [])).toBe(
      true,
    )
    expect(blocked([chip({ step: 'done' })], [])).toBe(false)
    expect(untranscribed({ key: '2', state: 'ready', attachment: text })).toBe(false)
  })

  it('drops the overflow of a PDF the model reads natively', () => {
    const long: Chip = {
      key: '1',
      state: 'ready',
      attachment: { ...pdf, overflow, derived: { mode: 'truncated', lines: 102 } },
    }
    const textChip: Chip = { key: '2', state: 'ready', attachment: { ...text, overflow } }
    const chips = [long, textChip]
    expect(readNatively(chips, [])).toBe(chips)
    const native = readNatively(chips, ['pdf'])
    expect(native[0]).toEqual({ key: '1', state: 'ready', attachment: pdf })
    expect(native[1]).toBe(textChip)
    expect(readNatively([{ key: '3', state: 'ready', attachment: pdf }], ['pdf'])[0]?.state).toBe('ready')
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

  it('blocks sending until the user chooses for a text over the budget, and sends the choice', () => {
    const overflow = { size: 3000, limit: 1024, lines: 300, keptLines: 102 }
    const long: Chip = { key: '1', state: 'ready', attachment: { ...text, overflow } }
    expect(undecided(long)).toBe(true)
    expect(blocked([long], [])).toBe(true)
    const truncated: Chip = {
      key: '1',
      state: 'ready',
      attachment: { ...text, overflow, derived: { mode: 'truncated', lines: 102 } },
    }
    expect(blocked([truncated], [])).toBe(false)
    const running: Chip = { ...truncated, summary: { step: 'running', done: 1, total: 3, local: true } }
    expect(blocked([running], [])).toBe(true)
    expect(toRef(text)).toEqual({ id: 't', name: 'n.md' })
    expect(toRef({ ...text, derived: { mode: 'truncated', lines: 2 } })).toEqual({
      id: 't',
      name: 'n.md',
      overflow: 'truncate',
    })
    expect(toRef({ ...text, derived: { mode: 'summary', chunks: 2 } })).toEqual({
      id: 't',
      name: 'n.md',
      overflow: 'summary',
    })
  })

  it('gives a chip the overflow of a refused send', () => {
    const plain: Chip = { key: '1', state: 'ready', attachment: text }
    const refusal = {
      code: 'attachment.over_budget',
      params: { name: 'n.md', size: '3000', limit: '1024', lines: '300', keptLines: '102' },
    }
    expect(withRefusal([plain], refusal)).toEqual([
      { ...plain, attachment: { ...text, overflow: { size: 3000, limit: 1024, lines: 300, keptLines: 102 } } },
    ])
    expect(withRefusal([plain], { code: 'internal', params: {} })).toEqual([plain])
    expect(withRefusal([plain], undefined)).toEqual([plain])
  })

  it('maps a result to its chip; an unknown kind shows as a plain file', () => {
    expect(toChip('k', { name: 'z', attachment: { ...image, kind: 'model3d' } })).toEqual({
      key: 'k',
      state: 'ready',
      attachment: { ...image, kind: 'text' },
    })
    const error = { code: 'attachment.unreadable', params: { name: 'z' } } as unknown as NonNullable<
      AttachResult['error']
    >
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

  it('frees a drop registered after the user left its conversation', async () => {
    let dropped: (r: unknown[]) => void = () => undefined
    api.attachDropped.mockReturnValueOnce(
      new Promise((resolve) => {
        dropped = resolve
      }),
    )
    const { result, rerender } = renderHook(({ scope }) => useAttachments(scope), { initialProps: { scope: 'c1' } })
    act(() => {
      api.drops.forEach((l) => {
        l({ drop: 'drop-1', names: ['a.png'] })
      })
    })
    expect(result.current.chips).toEqual([{ key: 'drop-1:0', state: 'loading', name: 'a.png' }])
    expect(result.current.picking).toBe(true)
    expect(api.attachDropped).toHaveBeenCalledWith('drop-1', [])
    rerender({ scope: 'c2' })
    await act(async () => {
      dropped([{ name: 'a.png', attachment: image }])
      await Promise.resolve()
    })
    expect(result.current.chips).toHaveLength(0)
    expect(api.removeAttachment).toHaveBeenCalledWith('i', 'a.png')
  })

  it('frees the files held when the scope changes, except those being sent', async () => {
    api.pickFiles.mockResolvedValueOnce([
      { name: 'a.png', attachment: image },
      { name: 'n.md', attachment: text },
    ])
    const { result, rerender, unmount } = renderHook(({ scope }) => useAttachments(scope), {
      initialProps: { scope: 'c1' },
    })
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
