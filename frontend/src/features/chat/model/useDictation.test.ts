import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useDictation } from './useDictation'

interface Backend {
  limits: { pasteTextChars: number; maxFileBytes: number; maxMessageBytes: number; maxAudioSeconds: number }
  missing: { size: number } | undefined
  missingError: Error | undefined
  stopError: Error | undefined
  answer: string
  stopped: number
  cancelled: number
  transcribed: number
  opened: number
  hold: Promise<void> | undefined
  limitsHold: Promise<void> | undefined
}

const api = vi.hoisted((): Backend => ({
  limits: { pasteTextChars: 5000, maxFileBytes: 32 << 20, maxMessageBytes: 64 << 20, maxAudioSeconds: 3600 },
  missing: undefined,
  missingError: undefined,
  stopError: undefined,
  answer: 'meet at noon',
  stopped: 0,
  cancelled: 0,
  transcribed: 0,
  opened: 0,
  hold: undefined,
  limitsHold: undefined,
}))

vi.mock('../api/chat', () => ({ attachmentLimits: async () => {
  await api.limitsHold
  return api.limits
} }))
vi.mock('../api/transcription', () => ({
  speechModelMissing: () => (api.missingError === undefined ? Promise.resolve(api.missing) : Promise.reject(api.missingError)),
  onSpeechModel: () => () => undefined,
}))
vi.mock('../api/dictation', () => ({
  transcribeDictation: () => {
    api.transcribed++
    return Object.assign(Promise.resolve(api.answer), { cancel: () => undefined })
  },
}))
vi.mock('../api/recorder', () => ({
  startRecording: async () => {
    api.opened++
    await api.hold
    return {
      stop: () => {
        api.stopped++
        return api.stopError === undefined ? Promise.resolve({ data: new Uint8Array([1]), mimeType: 'audio/webm' }) : Promise.reject(api.stopError)
      },
      cancel: () => {
        api.cancelled++
      },
    }
  },
}))

describe('useDictation', () => {
  // The fake time the test began.
  let start = 0
  beforeEach(() => {
    vi.useFakeTimers()
    api.limits = { pasteTextChars: 5000, maxFileBytes: 32 << 20, maxMessageBytes: 64 << 20, maxAudioSeconds: 3600 }
    api.missing = undefined
    api.missingError = undefined
    api.stopError = undefined
    api.answer = 'meet at noon'
    api.stopped = 0
    api.cancelled = 0
    api.transcribed = 0
    api.opened = 0
    api.hold = undefined
    api.limitsHold = undefined
    start = Date.now()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  const settle = async (ms = 0) => {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(ms)
    })
  }

  it('stops by itself before the size limit, itself before the duration limit, and transcribes', async () => {
    // 120 000 bytes at 32 kbit/s: 30 seconds.
    api.limits = { ...api.limits, maxFileBytes: 120_000 }
    const onText = vi.fn()
    const { result } = renderHook(() => useDictation({ scope: 'c1', onText }))
    act(() => {
      result.current.start()
    })
    await settle()
    expect(result.current.state.step).toBe('recording')
    await settle(27_999)
    expect(api.stopped).toBe(0)
    await settle(1)
    // Strictly before the limit: the decoder never finds it over.
    expect(api.stopped).toBe(1)
    expect(Date.now() - start).toBeLessThan(30_000)
    expect(api.transcribed).toBe(1)
    expect(onText).toHaveBeenCalledWith('meet at noon')
    // The notice says the limit of the settings.
    expect(result.current.message).toEqual({ kind: 'limit', minutes: 1 })
    expect(result.current.state.step).toBe('idle')
  })

  it('counts the limit from the start of the recorder, even when the settings come late', async () => {
    api.limits = { ...api.limits, maxAudioSeconds: 60 }
    let tell: () => void = () => undefined
    api.limitsHold = new Promise((resolve) => {
      tell = resolve
    })
    const { result } = renderHook(() => useDictation({ scope: 'c1', onText: vi.fn() }))
    act(() => {
      result.current.start()
    })
    await settle()
    expect(result.current.state.step).toBe('recording')
    await settle(40_000)
    tell()
    await settle(17_999)
    expect(api.stopped).toBe(0)
    await settle(1)
    expect(api.stopped).toBe(1)
    expect(Date.now() - start).toBe(58_000)
  })

  it('leaves Esc to an open popup or dialog, then cancels the recording', async () => {
    const { result } = renderHook(() => useDictation({ scope: 'c1', onText: vi.fn() }))
    act(() => {
      result.current.start()
    })
    await settle()
    const menu = document.createElement('ul')
    menu.setAttribute('role', 'listbox')
    document.body.append(menu)
    act(() => {
      document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    expect(result.current.state.step).toBe('recording')
    menu.remove()
    const esc = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    act(() => {
      document.body.dispatchEvent(esc)
    })
    expect(esc.defaultPrevented).toBe(true)
    expect(result.current.state.step).toBe('idle')
    expect(api.cancelled).toBe(1)
  })

  it('tells a recording that cannot be stopped as a microphone problem', async () => {
    api.stopError = new DOMException('', 'NotReadableError')
    const { result } = renderHook(() => useDictation({ scope: 'c1', onText: vi.fn() }))
    act(() => {
      result.current.start()
    })
    await settle()
    act(() => {
      result.current.stop()
    })
    await settle()
    expect(result.current.message).toEqual({ kind: 'microphone', problem: 'busy' })
    expect(api.transcribed).toBe(0)
  })

  it('tells a speech model that cannot be checked by its code', async () => {
    api.missingError = new Error('refused', { cause: { code: 'transcription.unavailable', params: {} } })
    const { result } = renderHook(() => useDictation({ scope: 'c1', onText: vi.fn() }))
    act(() => {
      result.current.start()
    })
    await settle()
    expect(result.current.message).toEqual({ kind: 'error', error: { code: 'transcription.unavailable', params: {} } })
    expect(result.current.state.step).toBe('idle')
    // The microphone is never opened: nothing is recorded.
    expect(api.opened).toBe(0)
  })

  it('drops a recording opened after it was cancelled, and stops nothing it does not hold', async () => {
    const { result, unmount } = renderHook(() => useDictation({ scope: 'c1', onText: vi.fn() }))
    act(() => {
      result.current.stop()
      result.current.start()
      result.current.cancel()
    })
    await settle()
    expect(api.opened).toBe(0)
    let open: () => void = () => undefined
    api.hold = new Promise((resolve) => {
      open = resolve
    })
    act(() => {
      result.current.start()
    })
    await settle()
    expect(api.opened).toBe(1)
    act(() => {
      result.current.cancel()
    })
    open()
    await settle()
    expect(api.cancelled).toBe(1)
    expect(result.current.state.step).toBe('idle')
    unmount()
  })
})
