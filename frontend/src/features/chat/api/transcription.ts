import { Events } from '@wailsio/runtime'
import * as ChatService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice'
import * as SpeechModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/speechmodelservice'

/**
 * Starts the transcription of a registered audio or video, on the user's
 * machine (E17-13): its progress comes through `onTranscription`.
 * `conversationId` is '' before the first message.
 */
export async function transcribe(conversationId: string, id: string, name: string): Promise<void> {
  await ChatService.Transcribe(conversationId, id, name)
}

/** Stops the transcription being made of a file. */
export async function cancelTranscription(id: string, name: string): Promise<boolean> {
  return ChatService.CancelTranscription(id, name)
}

/** A segment of a stored transcript, in seconds. */
export interface TranscriptSegment {
  start: number
  end: number
  text: string
}

/** A stored transcript, as the "Show transcript" dialog shows it. */
export interface Transcript {
  durationSeconds: number
  segments: TranscriptSegment[]
}

/** The stored transcript of an audio or video of the conversation. */
export async function attachmentTranscript(conversationId: string, id: string): Promise<Transcript> {
  const t = await ChatService.AttachmentTranscript(conversationId, id)
  return { durationSeconds: t.durationSeconds, segments: t.segments ?? [] }
}

/** A step of a transcription, by file (id and name). */
export type TranscriptionProgress =
  | { id: string; name: string; state: 'running'; percent: number }
  | { id: string; name: string; state: 'done'; durationSeconds: number }
  | { id: string; name: string; state: 'cancelled' }
  | { id: string; name: string; state: 'failed'; error: unknown }

function asNumber(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

function asTranscription(data: unknown): TranscriptionProgress | undefined {
  if (typeof data !== 'object' || data === null) {
    return undefined
  }
  const { id, name, state, percent, durationSeconds, error } = data as Record<string, unknown>
  if (typeof id !== 'string' || typeof name !== 'string') {
    return undefined
  }
  switch (state) {
    case 'running':
      return { id, name, state, percent: asNumber(percent) }
    case 'done':
      return { id, name, state, durationSeconds: asNumber(durationSeconds) }
    case 'cancelled':
      return { id, name, state }
    case 'failed':
      return { id, name, state, error }
    default:
      return undefined
  }
}

/** Calls `listener` at each step of the transcriptions being made. */
export function onTranscription(listener: (progress: TranscriptionProgress) => void): () => void {
  return Events.On('attachments:transcription', (event) => {
    const progress = asTranscription(event.data)
    if (progress !== undefined) {
      listener(progress)
    }
  })
}

/** What the speech model of the settings still needs to download, in bytes; undefined when it is in place. */
export async function speechModelMissing(): Promise<{ size: number } | undefined> {
  const need = await SpeechModelService.Missing()
  return need === null ? undefined : { size: need.size }
}

/** Starts the download of the speech model the user asked for: its progress comes through `onSpeechModel`. */
export async function downloadSpeechModel(): Promise<void> {
  await SpeechModelService.Download()
}

/** Stops the download of the speech model. */
export async function cancelSpeechModelDownload(): Promise<boolean> {
  return SpeechModelService.CancelDownload()
}

/** A step of the download of the speech model. */
export type SpeechModelProgress =
  | { state: 'running'; percent: number }
  | { state: 'done' }
  | { state: 'cancelled' }
  | { state: 'failed'; error: unknown }

function asSpeechModel(data: unknown): SpeechModelProgress | undefined {
  if (typeof data !== 'object' || data === null) {
    return undefined
  }
  const { state, percent, error } = data as Record<string, unknown>
  switch (state) {
    case 'running':
      return { state, percent: asNumber(percent) }
    case 'done':
    case 'cancelled':
      return { state }
    case 'failed':
      return { state, error }
    default:
      return undefined
  }
}

/** Calls `listener` at each step of the download of the speech model. */
export function onSpeechModel(listener: (progress: SpeechModelProgress) => void): () => void {
  return Events.On('speech:model', (event) => {
    const progress = asSpeechModel(event.data)
    if (progress !== undefined) {
      listener(progress)
    }
  })
}
