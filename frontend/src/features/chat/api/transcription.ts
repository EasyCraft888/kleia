import { Events } from '@wailsio/runtime'
import * as ChatService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice'

/**
 * Starts the transcription of a registered audio or video, by the provider
 * chosen for transcription (E17-13, E38-16): its progress comes through
 * `onTranscription`.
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
