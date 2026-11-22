import { useCallback, useEffect, useRef, useState } from 'react'
import { toAppError, type AppError } from '@/shared/errors'
import {
  attachBytes,
  attachDropped,
  cancelSummary,
  estimateSummary,
  onDropped,
  onPicking,
  onSummary,
  pickFiles,
  removeAttachment,
  summarize as startSummary,
  tooLargeFile,
  unreadableFile,
  type ComposerLimits,
  type AttachResult,
  type SummaryProgress,
} from '../api/chat'
import {
  cancelSpeechModelDownload,
  cancelTranscription,
  downloadSpeechModel,
  onSpeechModel,
  onTranscription,
  transcribe,
  type TranscriptionProgress,
} from '../api/transcription'
import { attached, isTranscribed, toChip, type Chip, type SpeechDownload, type SummaryStep, type TranscriptionStep } from './attachments'
import type { Attachment, TextOverflow } from './thread'

/**
 * A file of a paste (E17-6), named when the paste happens, before it is
 * read: `size` is its size as the clipboard tells it, and `read` gives its
 * bytes, undefined when it cannot be read. `text` is the text of a pasted
 * text, kept on its chip to paste it back as text.
 */
export interface PastedFile {
  name: string
  mediaType: string
  size: number
  read: () => Promise<Uint8Array | undefined>
  text?: string
}

export interface Attachments {
  chips: readonly Chip[]
  /** Error of the dialog or of a removal. */
  failure: AppError | undefined
  /** A dialog is open or files picked or dropped are being registered: one pick at a time. */
  picking: boolean
  /** Opens the native dialog; the files picked are added in order. */
  pick: () => void
  /** Removes a chip; an attached file is freed. */
  remove: (key: string) => void
  /**
   * Attaches the files of a paste, in order: loading at once, then read one
   * by one, a file over the per-file limit of `limits` never read.
   */
  paste: (files: readonly PastedFile[], limits: Promise<ComposerLimits>) => void
  /**
   * Removes the chip of a pasted text, its file freed, and gives its text
   * back to type it in; undefined for another chip.
   */
  unpaste: (key: string) => string | undefined
  /**
   * Sends the attached files through `deliver`; the chips are cleared once
   * it succeeds and kept when it fails, for the user to retry or remove.
   */
  send: (deliver: (files: Attachment[]) => Promise<boolean>) => void
  /** A text over the budget is sent truncated to the lines that fit. */
  truncate: (key: string, overflow: TextOverflow) => void
  /** Estimates the summary of a text over the budget, for the user to confirm. */
  summarize: (key: string, overflow: TextOverflow) => void
  /** Starts the summary the user confirmed. */
  confirmSummary: (key: string) => void
  /** After the local model failed: the estimate of the conversation's model, to confirm. */
  summarizeWithSelected: (key: string) => void
  /** Stops a summary being made, or leaves its estimate. */
  cancelSummary: (key: string) => void
  /** The download of the speech model, shared by the chips waiting for it (E17-13). */
  speech: SpeechDownload
  /** Stops the transcription of an audio or a video. */
  cancelTranscription: (key: string) => void
  /** Starts the transcription of an audio or a video again. */
  retryTranscription: (key: string) => void
  /** Downloads the speech model the user accepted; the waiting transcriptions start once it is done. */
  downloadSpeechModel: () => void
  /** Stops the download of the speech model. */
  cancelSpeechModelDownload: () => void
}

type ReadyChip = Extract<Chip, { state: 'ready' }>

/** A chip without its summary step. */
function settled(chip: ReadyChip): ReadyChip {
  const out = { ...chip }
  delete out.summary
  return out
}

/** The step a transcription event moves a chip to. */
function transcriptionStep(progress: TranscriptionProgress): TranscriptionStep {
  switch (progress.state) {
    case 'running':
      return { step: 'running', percent: progress.percent }
    case 'done':
      return { step: 'done' }
    case 'cancelled':
      return { step: 'cancelled' }
    case 'failed': {
      const error = toAppError(progress.error)
      return error.code === 'transcription.model_missing'
        ? { step: 'modelMissing', size: Number(error.params['size'] ?? 0) }
        : { step: 'failed', error }
    }
  }
}

/** A chip moved by a transcription event: the duration of the file once done. */
function transcribed(chip: ReadyChip, progress: TranscriptionProgress): ReadyChip {
  const next = { ...chip, transcription: transcriptionStep(progress) }
  if (progress.state === 'done' && progress.durationSeconds > 0) {
    next.attachment = { ...chip.attachment, durationSeconds: progress.durationSeconds }
  }
  return next
}

/** Whether a chip is an audio or a video whose transcription runs. */
function transcribing(chip: Chip | undefined): chip is ReadyChip {
  return chip?.state === 'ready' && chip.transcription?.step === 'running'
}

function free(attachments: readonly Attachment[]): void {
  for (const a of attachments) {
    // Best effort: a registration left behind is deleted when Kleia quits.
    removeAttachment(a.id, a.name).catch(() => undefined)
  }
}

/** The code of a transcription asked while one runs for the same bytes. */
const BUSY = 'agent.busy'

/** A chip just registered: an audio or a video starts its transcription. */
function withTranscription(chip: Chip): Chip {
  return chip.state === 'ready' && isTranscribed(chip.attachment.kind) ? { ...chip, transcription: { step: 'running', percent: 0 } } : chip
}

/** Reads and registers one pasted file, against the ids `held`, which it joins once attached. */
async function pasteOne(f: PastedFile, maxFileBytes: number, held: string[]): Promise<AttachResult> {
  if (maxFileBytes > 0 && f.size > maxFileBytes) {
    return tooLargeFile(f.name, f.size, maxFileBytes)
  }
  const data = await f.read()
  if (data === undefined) {
    return unreadableFile(f.name)
  }
  const result = await attachBytes(f.name, f.mediaType, data, [...held])
  if (result.attachment !== undefined && result.attachment !== null) {
    held.push(result.attachment.id)
  }
  return result
}

/**
 * The attachments of the message being written (E17-4). The files picked
 * show loading once the dialog closes (the picking event of their batch),
 * the files dropped on the chat as soon as they are dropped (E17-5), then
 * attached or refused one by one. They belong to `scope`, the
 * conversation being written to: when it changes, or the composer goes
 * away, the files held are freed and the chips emptied.
 */
export function useAttachments(scope: unknown, conversationId = ''): Attachments {
  const [chips, setChips] = useState<readonly Chip[]>([])
  const [failure, setFailure] = useState<unknown>(undefined)
  const [pickingCount, setPickingCount] = useState(0)
  const chipsRef = useRef(chips)
  const pending = useRef(new Set<string>())
  // Ids of a message being sent: never freed under it.
  const sending = useRef(new Set<string>())
  const generation = useRef(0)
  const batches = useRef(0)
  const pastes = useRef(0)
  const [speech, setSpeech] = useState<SpeechDownload>({ state: 'idle' })
  const conversation = useRef(conversationId)

  useEffect(() => {
    chipsRef.current = chips
  }, [chips])
  useEffect(() => {
    conversation.current = conversationId
  }, [conversationId])

  // After the local model failed, the retry the conversation's model offers.
  const offerSelected = useRef<(key: string, attachment: Attachment) => void>(() => undefined)
  const update = useCallback((key: string, change: (chip: ReadyChip) => Chip) => {
    setChips((previous) => previous.map((c) => (c.key === key && c.state === 'ready' ? change(c) : c)))
  }, [])
  const step = useCallback(
    (key: string, summary: SummaryStep | undefined) => {
      update(key, (chip) => (summary === undefined ? settled(chip) : { ...chip, summary }))
    },
    [update],
  )

  // Starts the transcription of audio and video chips, on the user's
  // machine: their progress comes through onTranscription.
  const startTranscriptions = useCallback(
    (started: readonly ReadyChip[]) => {
      for (const chip of started) {
        transcribe(conversation.current, chip.attachment.id, chip.attachment.name).catch((error: unknown) => {
          const failure = toAppError(error)
          if (failure.code !== BUSY) {
            update(chip.key, (c) => ({ ...c, transcription: { step: 'failed', error: failure } }))
          }
        })
      }
    },
    [update],
  )
  // The chips of audio and video, running again from 0.
  const restart = useCallback(
    (match: (chip: ReadyChip) => boolean) => {
      const started = chipsRef.current.filter((c): c is ReadyChip => c.state === 'ready' && isTranscribed(c.attachment.kind) && match(c))
      if (started.length === 0) {
        return
      }
      const keys = new Set(started.map((c) => c.key))
      setChips((previous) =>
        previous.map((c) => (c.state === 'ready' && keys.has(c.key) ? { ...c, transcription: { step: 'running', percent: 0 } } : c)),
      )
      startTranscriptions(started)
    },
    [startTranscriptions],
  )

  // The transcriptions being made: their progress, then their outcome. One
  // run per bytes: it moves every chip of those bytes, whatever its name; a
  // chip whose own request found the run busy waits for it.
  useEffect(
    () =>
      onTranscription((progress) => {
        if (progress.state === 'failed' && toAppError(progress.error).code === BUSY) {
          return
        }
        setChips((previous) => previous.map((c) => (transcribing(c) && c.attachment.id === progress.id ? transcribed(c, progress) : c)))
      }),
    [],
  )

  // The download of the speech model: once done, the chips waiting for it
  // are transcribed.
  useEffect(
    () =>
      onSpeechModel((progress) => {
        switch (progress.state) {
          case 'running':
            setSpeech({ state: 'running', percent: progress.percent })
            return
          case 'failed':
            setSpeech({ state: 'failed', error: toAppError(progress.error) })
            return
          case 'cancelled':
            setSpeech({ state: 'idle' })
            return
          case 'done':
            setSpeech({ state: 'idle' })
            restart((c) => c.transcription?.step === 'modelMissing')
        }
      }),
    [restart],
  )

  // The summaries being made: their progress, then their outcome.
  useEffect(
    () =>
      onSummary((progress: SummaryProgress) => {
        setChips((previous) =>
          previous.map((c) => {
            if (c.state !== 'ready' || c.attachment.id !== progress.id || c.attachment.name !== progress.name || c.summary?.step !== 'running') {
              return c
            }
            const chip = settled(c)
            switch (progress.state) {
              case 'running':
                return { ...chip, summary: { ...c.summary, done: progress.done, total: progress.total } }
              case 'done':
                return { ...chip, attachment: { ...chip.attachment, derived: { mode: 'summary', chunks: progress.chunks } } }
              case 'cancelled':
                return chip
              case 'failed':
                if (c.summary.local) {
                  offerSelected.current(c.key, c.attachment)
                }
                return { ...chip, summary: { step: 'failed', error: toAppError(progress.error) } }
            }
          }),
        )
      }),
    [],
  )

  useEffect(
    () =>
      onPicking(({ batch, names }) => {
        if (pending.current.has(batch)) {
          setChips((previous) => [
            ...previous,
            ...names.map((name, i): Chip => ({ key: `${batch}:${String(i)}`, state: 'loading', name })),
          ])
        }
      }),
    [],
  )

  // Another conversation, or the composer unmounted: free what is held.
  useEffect(() => {
    const box = chipsRef
    const inFlight = sending.current
    const counter = generation
    return () => {
      counter.current++
      for (const c of box.current) {
        if (c.state === 'ready' && c.summary?.step === 'running') {
          cancelSummary(c.attachment.id, c.attachment.name).catch(() => undefined)
        }
        if (transcribing(c)) {
          cancelTranscription(c.attachment.id, c.attachment.name).catch(() => undefined)
        }
      }
      free(attached(box.current).filter((a) => !inFlight.has(a.id)))
      setChips([])
      setFailure(undefined)
    }
  }, [scope])

  // Registers a batch of files, picked, dropped or pasted, against the
  // files the message already holds; its loading chips are replaced by the
  // outcomes, each completed by `complete`.
  const register = useCallback(
    (batch: string, run: (accepted: string[]) => Promise<AttachResult[]>, complete: (chip: Chip, index: number) => Chip = (c) => c) => {
    const at = generation.current
    pending.current.add(batch)
    setPickingCount((n) => n + 1)
    setFailure(undefined)
    const accepted = attached(chipsRef.current).map((a) => a.id)
    const ofBatch = (c: Chip) => c.key.startsWith(`${batch}:`)
    run(accepted)
      .then((results) => {
        const fresh = results.map((r, i) => withTranscription(complete(toChip(`${batch}:${String(i)}`, r), i)))
        if (at !== generation.current) {
          // Picked for a conversation the user has left.
          free(attached(fresh))
          return
        }
        setChips((previous) => [...previous.filter((c) => !ofBatch(c)), ...fresh])
        startTranscriptions(fresh.filter(transcribing))
      })
      .catch((error: unknown) => {
        setFailure(error)
        setChips((previous) => previous.filter((c) => !ofBatch(c)))
      })
      .finally(() => {
        pending.current.delete(batch)
        setPickingCount((n) => n - 1)
      })
    },
    [startTranscriptions],
  )

  const pick = useCallback(() => {
    batches.current++
    const batch = `pick-${String(batches.current)}`
    register(batch, (accepted) => pickFiles(batch, accepted))
  }, [register])

  // Files dropped on the chat: loading at once, then claimed (E17-5). A
  // drop never sends: the files wait in the composer, the agent running or
  // not.
  useEffect(
    () =>
      onDropped(({ drop, names }) => {
        setChips((previous) => [
          ...previous,
          ...names.map((name, i): Chip => ({ key: `${drop}:${String(i)}`, state: 'loading', name })),
        ])
        register(drop, (accepted) => attachDropped(drop, accepted))
      }),
    [register],
  )

  const paste = useCallback(
    (files: readonly PastedFile[], limits: Promise<ComposerLimits>) => {
      if (files.length === 0) {
        return
      }
      pastes.current++
      const batch = `paste-${String(pastes.current)}`
      setChips((previous) => [...previous, ...files.map((f, i): Chip => ({ key: `${batch}:${String(i)}`, state: 'loading', name: f.name }))])
      register(
        batch,
        async (accepted) => {
          const { maxFileBytes } = await limits
          // One by one: each counts the files pasted before it, and only
          // one is held in memory at a time.
          const held = [...accepted]
          const results: AttachResult[] = []
          for (const f of files) {
            results.push(await pasteOne(f, maxFileBytes, held))
          }
          return results
        },
        (chip, i) => {
          const text = files[i]?.text
          return chip.state === 'ready' && text !== undefined ? { ...chip, pasted: text } : chip
        },
      )
    },
    [register],
  )

  const remove = useCallback((key: string) => {
    const chip = chipsRef.current.find((c) => c.key === key)
    setChips((previous) => previous.filter((c) => c.key !== key))
    if (chip?.state === 'ready') {
      if (chip.summary?.step === 'running') {
        cancelSummary(chip.attachment.id, chip.attachment.name).catch(() => undefined)
      }
      // The run of these bytes goes on for another chip holding them.
      const shared = chipsRef.current.some((c) => c.key !== key && c.state === 'ready' && c.attachment.id === chip.attachment.id)
      if (transcribing(chip) && !shared) {
        cancelTranscription(chip.attachment.id, chip.attachment.name).catch(() => undefined)
      }
      removeAttachment(chip.attachment.id, chip.attachment.name).catch(setFailure)
    }
  }, [])

  const unpaste = useCallback(
    (key: string) => {
      const chip = chipsRef.current.find((c) => c.key === key)
      if (chip?.state !== 'ready' || chip.pasted === undefined) {
        return undefined
      }
      remove(key)
      return chip.pasted
    },
    [remove],
  )

  const truncate = useCallback(
    (key: string, overflow: TextOverflow) => {
      update(key, (c) => ({
        ...settled(c),
        attachment: { ...c.attachment, overflow, derived: { mode: 'truncated', lines: overflow.keptLines } },
      }))
    },
    [update],
  )

  const summarize = useCallback(
    (key: string, overflow: TextOverflow) => {
      const chip = chipsRef.current.find((c) => c.key === key)
      if (chip?.state !== 'ready') {
        return
      }
      const attachment = { ...chip.attachment }
      delete attachment.derived
      update(key, (c) => ({ ...c, attachment: { ...attachment, overflow }, summary: { step: 'estimating' } }))
      estimateSummary(conversationId, attachment.id, attachment.name)
        .then((estimate) => {
          step(key, { step: 'confirm', estimate, selected: false })
        })
        .catch((error: unknown) => {
          step(key, { step: 'failed', error: toAppError(error) })
        })
    },
    [conversationId, step, update],
  )

  const confirmSummary = useCallback(
    (key: string) => {
      const chip = chipsRef.current.find((c) => c.key === key)
      if (chip?.state !== 'ready' || chip.summary?.step !== 'confirm') {
        return
      }
      const { estimate, selected } = chip.summary
      step(key, { step: 'running', done: 0, total: estimate.steps, local: estimate.local })
      startSummary(conversationId, chip.attachment.id, chip.attachment.name, selected).catch((error: unknown) => {
        step(key, { step: 'failed', error: toAppError(error) })
      })
    },
    [conversationId, step],
  )

  useEffect(() => {
    offerSelected.current = (key, attachment) => {
      // Never switched silently: the user confirms the other model.
      estimateSummary(conversationId, attachment.id, attachment.name, true)
        .then((fallback) => {
          if (!fallback.local) {
            update(key, (c) => (c.summary?.step === 'failed' ? { ...c, summary: { ...c.summary, fallback } } : c))
          }
        })
        .catch(() => undefined)
    }
  }, [conversationId, update])

  const summarizeWithSelected = useCallback(
    (key: string) => {
      const chip = chipsRef.current.find((c) => c.key === key)
      if (chip?.state === 'ready' && chip.summary?.step === 'failed' && chip.summary.fallback !== undefined) {
        step(key, { step: 'confirm', estimate: chip.summary.fallback, selected: true })
      }
    },
    [step],
  )

  const stopSummary = useCallback(
    (key: string) => {
      const chip = chipsRef.current.find((c) => c.key === key)
      if (chip?.state !== 'ready') {
        return
      }
      if (chip.summary?.step === 'running') {
        // The cancelled event ends it; nothing is left to send.
        cancelSummary(chip.attachment.id, chip.attachment.name).catch(setFailure)
        return
      }
      step(key, undefined)
    },
    [step],
  )

  const stopTranscription = useCallback((key: string) => {
    const chip = chipsRef.current.find((c) => c.key === key)
    if (transcribing(chip)) {
      // The cancelled event ends it.
      cancelTranscription(chip.attachment.id, chip.attachment.name).catch(setFailure)
    }
  }, [])

  const retryTranscription = useCallback(
    (key: string) => {
      restart((c) => c.key === key && c.transcription?.step !== 'running' && c.transcription?.step !== 'done')
    },
    [restart],
  )

  const download = useCallback(() => {
    setSpeech({ state: 'running', percent: 0 })
    downloadSpeechModel().catch((error: unknown) => {
      setSpeech({ state: 'failed', error: toAppError(error) })
    })
  }, [])

  const stopDownload = useCallback(() => {
    cancelSpeechModelDownload().catch(setFailure)
  }, [])

  const send = useCallback((deliver: (files: Attachment[]) => Promise<boolean>) => {
    const keys = new Set(chipsRef.current.map((c) => c.key))
    const files = attached(chipsRef.current)
    const at = generation.current
    files.forEach((a) => sending.current.add(a.id))
    setFailure(undefined)
    void deliver(files).then((sent) => {
      files.forEach((a) => sending.current.delete(a.id))
      if (at !== generation.current) {
        // Refused after the user left the conversation: nobody shows them.
        if (!sent) {
          free(files)
        }
        return
      }
      if (sent) {
        setChips((previous) => previous.filter((c) => !keys.has(c.key)))
      }
    })
  }, [])

  return {
    chips,
    failure: failure === undefined ? undefined : toAppError(failure),
    picking: pickingCount > 0,
    pick,
    remove,
    paste,
    unpaste,
    send,
    truncate,
    summarize,
    confirmSummary,
    summarizeWithSelected,
    cancelSummary: stopSummary,
    speech,
    cancelTranscription: stopTranscription,
    retryTranscription,
    downloadSpeechModel: download,
    cancelSpeechModelDownload: stopDownload,
  }
}
