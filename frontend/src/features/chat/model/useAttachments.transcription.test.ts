import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { TranscriptionProgress } from '../api/transcription'
import type { Chip } from './attachments'
import { useAttachments } from './useAttachments'

const api = vi.hoisted(() => ({
  pickFiles: vi.fn((): Promise<unknown[]> => Promise.resolve([])),
  removeAttachment: vi.fn((): Promise<void> => Promise.resolve()),
  attachDropped: vi.fn((): Promise<unknown[]> => Promise.resolve([])),
  onDropped: () => () => undefined,
  onPicking: () => () => undefined,
  onSummary: () => () => undefined,
  estimateSummary: vi.fn(),
  summarize: vi.fn(),
  cancelSummary: vi.fn(),
}))

const transcription = vi.hoisted(() => {
  const listeners = new Set<(p: TranscriptionProgress) => void>()
  return {
    listeners,
    emit(p: TranscriptionProgress) {
      listeners.forEach((l) => {
        l(p)
      })
    },
    transcribe: vi.fn((): Promise<void> => Promise.resolve()),
    cancelTranscription: vi.fn((): Promise<boolean> => Promise.resolve(true)),
    onTranscription: (l: (p: TranscriptionProgress) => void) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    onSpeechModel: () => () => undefined,
    downloadSpeechModel: vi.fn(),
    cancelSpeechModelDownload: vi.fn(),
  }
})

vi.mock('../api/chat', () => api)
vi.mock('../api/transcription', () => transcription)

/** The same bytes, attached under a name. */
function memo(name: string) {
  return { name, attachment: { id: 'm', name, mediaType: 'audio/mpeg', size: 3, kind: 'audio', available: true } }
}

function steps(chips: readonly Chip[]): (string | undefined)[] {
  return chips.map((c) => (c.state === 'ready' ? c.transcription?.step : undefined))
}

describe('the same bytes attached as two chips', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    transcription.listeners.clear()
  })

  for (const [label, names] of [
    ['under two names', ['memo.mp3', 'copy.mp3']],
    ['under the same name', ['memo.mp3', 'memo.mp3']],
  ] as const) {
    it(`share one transcription, ${label}`, async () => {
      api.pickFiles.mockResolvedValueOnce(names.map(memo))
      const { result } = renderHook(() => useAttachments('c1', 'c1'))
      act(() => {
        result.current.pick()
      })
      await waitFor(() => {
        expect(steps(result.current.chips)).toEqual(['running', 'running'])
      })
      expect(transcription.transcribe).toHaveBeenCalledTimes(2)
      // The second request finds the run of the first: it waits for it.
      act(() => {
        transcription.emit({ id: 'm', name: names[1], state: 'failed', error: { code: 'agent.busy', params: {} } })
        transcription.emit({ id: 'm', name: names[0], state: 'running', percent: 40 })
      })
      expect(result.current.chips.map((c) => (c.state === 'ready' ? c.transcription : undefined))).toEqual([
        { step: 'running', percent: 40 },
        { step: 'running', percent: 40 },
      ])
      // Removing one chip leaves the run to the other.
      act(() => {
        result.current.remove(result.current.chips[1]?.key ?? '')
      })
      expect(transcription.cancelTranscription).not.toHaveBeenCalled()
      act(() => {
        transcription.emit({ id: 'm', name: names[0], state: 'done', durationSeconds: 6 })
      })
      expect(steps(result.current.chips)).toEqual(['done'])
      // Done: Retry has nothing to start again.
      act(() => {
        result.current.retryTranscription(result.current.chips[0]?.key ?? '')
      })
      expect(steps(result.current.chips)).toEqual(['done'])
      expect(transcription.transcribe).toHaveBeenCalledTimes(2)
    })
  }

  it('cancels the run when the only chip of the bytes is removed', async () => {
    api.pickFiles.mockResolvedValueOnce([memo('memo.mp3')])
    const { result } = renderHook(() => useAttachments('c1', 'c1'))
    act(() => {
      result.current.pick()
    })
    await waitFor(() => {
      expect(steps(result.current.chips)).toEqual(['running'])
    })
    act(() => {
      result.current.remove(result.current.chips[0]?.key ?? '')
    })
    expect(transcription.cancelTranscription).toHaveBeenCalledWith('m', 'memo.mp3')
  })

  it('treats a busy request as still running', async () => {
    transcription.transcribe.mockRejectedValueOnce({ code: 'agent.busy' })
    transcription.transcribe.mockRejectedValueOnce({ code: 'transcription.unavailable' })
    api.pickFiles.mockResolvedValueOnce([memo('memo.mp3'), { ...memo('other.mp3'), attachment: { ...memo('other.mp3').attachment, id: 'o' } }])
    const { result } = renderHook(() => useAttachments('c1', 'c1'))
    act(() => {
      result.current.pick()
    })
    await waitFor(() => {
      expect(steps(result.current.chips)).toEqual(['running', 'failed'])
    })
  })
})
