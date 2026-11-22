import { useCallback, useEffect, useRef, useState } from 'react'
import { toAppError, type AppError } from '@/shared/errors'
import { attachmentLimits } from '../api/chat'
import { transcribeDictation, type PendingTranscription } from '../api/dictation'
import { startRecording, type Recording } from '../api/recorder'
import { onSpeechModel, speechModelMissing } from '../api/transcription'
import { autoStopSeconds, limitMinutes, microphoneProblem, recordingLimitSeconds, type MicrophoneProblem } from './dictation'

/** Where a dictation is. */
export type DictationState =
  | { step: 'idle' }
  /** The speech model is being checked, then the microphone opened. */
  | { step: 'starting' }
  /** No speech model: its download is offered, of `size` bytes. */
  | { step: 'modelMissing'; size: number }
  | { step: 'recording'; elapsed: number }
  | { step: 'transcribing' }

/** What the composer tells of the last dictation. */
export type DictationMessage =
  | { kind: 'silence' }
  | { kind: 'limit'; minutes: number }
  | { kind: 'microphone'; problem: MicrophoneProblem }
  | { kind: 'error'; error: AppError }

export interface Dictation {
  state: DictationState
  message: DictationMessage | undefined
  /** Checks the speech model, then records. */
  start: () => void
  /** Stops the recording and transcribes it; the text goes to `onText`. */
  stop: () => void
  /** Drops the recording or its transcription: nothing is typed in. */
  cancel: () => void
}

export interface DictationOptions {
  /** The conversation written to: a dictation does not follow the user into another one. */
  scope: unknown
  /** Types the dictated text in, never empty. */
  onText: (text: string) => void
}

/** How often the elapsed time is read again, in milliseconds. */
const TICK_MS = 500

/** A dialog, or a popup (the "/" skill menu, a listbox, a menu): Esc closes it first. */
function isEscapeTaken(): boolean {
  return document.querySelector('[role="dialog"], [role="alertdialog"], [role="listbox"], [role="menu"]') !== null
}

/**
 * The dictation of the composer (E17-14): idle → starting (the speech model
 * checked, the microphone opened) → recording, with its elapsed time →
 * transcribing → idle. Without the speech model it offers its download and
 * records nothing; once downloaded, the user starts again. The recording
 * stops by itself at the duration limit of audio, or the per-file size limit
 * at the recorder's bit rate, and is transcribed with a notice. Esc, while
 * it records or transcribes, cancels it before anything else hears the key,
 * unless a dialog or a popup is open: Esc closes that first.
 * Switching conversation, or the composer going away, cancels it.
 */
export function useDictation({ scope, onText }: DictationOptions): Dictation {
  const [state, setState] = useState<DictationState>({ step: 'idle' })
  const [message, setMessage] = useState<DictationMessage | undefined>(undefined)
  // Each start and each cancel is a new run: what an older one answers late is dropped.
  const run = useRef(0)
  const recording = useRef<Recording | undefined>(undefined)
  const transcription = useRef<PendingTranscription | undefined>(undefined)
  const tick = useRef<ReturnType<typeof setInterval> | undefined>(undefined)
  const limit = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const typeIn = useRef(onText)
  useEffect(() => {
    typeIn.current = onText
  }, [onText])

  const clearTimers = useCallback(() => {
    clearInterval(tick.current)
    clearTimeout(limit.current)
    tick.current = undefined
    limit.current = undefined
  }, [])

  const cancel = useCallback(() => {
    run.current++
    clearTimers()
    recording.current?.cancel()
    recording.current = undefined
    void transcription.current?.cancel()
    transcription.current = undefined
    setState({ step: 'idle' })
  }, [clearTimers])

  // limitSeconds: the recording stopped by itself at that limit.
  const finish = useCallback(
    (limitSeconds?: number) => {
      const rec = recording.current
      if (rec === undefined) {
        return
      }
      recording.current = undefined
      clearTimers()
      const at = run.current
      setState({ step: 'transcribing' })
      const failed = (next: DictationMessage) => {
        if (at === run.current) {
          transcription.current = undefined
          setState({ step: 'idle' })
          setMessage(next)
        }
      }
      rec.stop().then(
        (recorded) => {
          if (at !== run.current) {
            return
          }
          const pending = transcribeDictation(recorded.data)
          transcription.current = pending
          void pending.then(
            (text) => {
              if (at !== run.current) {
                return
              }
              transcription.current = undefined
              setState({ step: 'idle' })
              if (text.trim() === '') {
                setMessage({ kind: 'silence' })
                return
              }
              typeIn.current(text.trim())
              setMessage(limitSeconds === undefined ? undefined : { kind: 'limit', minutes: limitMinutes(limitSeconds) })
            },
            (error: unknown) => {
              failed({ kind: 'error', error: toAppError(error) })
            },
          )
        },
        (error: unknown) => {
          failed({ kind: 'microphone', problem: microphoneProblem(error) })
        },
      )
    },
    [clearTimers],
  )

  const record = useCallback(
    async (at: number, limits: Promise<{ maxAudioSeconds: number; maxFileBytes: number } | undefined>) => {
      let rec: Recording
      try {
        rec = await startRecording()
      } catch (error) {
        if (at === run.current) {
          setState({ step: 'idle' })
          setMessage({ kind: 'microphone', problem: microphoneProblem(error) })
        }
        return
      }
      if (at !== run.current) {
        rec.cancel()
        return
      }
      // The recorder started when it was handed back: time counts from here.
      const opened = Date.now()
      recording.current = rec
      setState({ step: 'recording', elapsed: 0 })
      tick.current = setInterval(() => {
        setState({ step: 'recording', elapsed: (Date.now() - opened) / 1000 })
      }, TICK_MS)
      void limits.then((known) => {
        if (at !== run.current || recording.current !== rec) {
          return
        }
        const seconds = recordingLimitSeconds(known?.maxAudioSeconds ?? 0, known?.maxFileBytes ?? 0)
        // Stopped before the limit, so that the decoder does not find it a little over.
        const left = autoStopSeconds(seconds) * 1000 - (Date.now() - opened)
        limit.current = setTimeout(() => {
          finish(seconds)
        }, Math.max(0, left))
      })
    },
    [finish],
  )

  const start = useCallback(() => {
    const at = ++run.current
    setMessage(undefined)
    setState({ step: 'starting' })
    // Read while the speech model is checked.
    const limits = attachmentLimits().catch(() => undefined)
    speechModelMissing().then(
      (missing) => {
        if (at !== run.current) {
          return
        }
        if (missing !== undefined) {
          setState({ step: 'modelMissing', size: missing.size })
          return
        }
        void record(at, limits)
      },
      (error: unknown) => {
        if (at === run.current) {
          setState({ step: 'idle' })
          setMessage({ kind: 'error', error: toAppError(error) })
        }
      },
    )
  }, [record])

  const stop = useCallback(() => {
    finish()
  }, [finish])

  // Once the speech model is in place, the user chooses Dictate again.
  useEffect(
    () =>
      onSpeechModel((progress) => {
        if (progress.state === 'done') {
          setState((s) => (s.step === 'modelMissing' ? { step: 'idle' } : s))
        }
      }),
    [],
  )

  // Esc belongs to the dictation first, then to the agent (ChatView checks defaultPrevented).
  const active = state.step === 'starting' || state.step === 'recording' || state.step === 'transcribing'
  useEffect(() => {
    if (!active) {
      return
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || isEscapeTaken()) {
        return
      }
      event.preventDefault()
      event.stopPropagation()
      cancel()
    }
    document.addEventListener('keydown', onKeyDown, true)
    return () => {
      document.removeEventListener('keydown', onKeyDown, true)
    }
  }, [active, cancel])

  // Another conversation, or the composer gone: the dictation is dropped.
  useEffect(
    () => () => {
      cancel()
      setMessage(undefined)
    },
    [scope, cancel],
  )

  return { state, message, start, stop, cancel }
}
