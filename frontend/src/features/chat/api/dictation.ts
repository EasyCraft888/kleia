import { System, type CancellablePromise } from '@wailsio/runtime'
import * as DictationService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/dictationservice'
import type { Platform } from '../model/dictation'
import { toBase64 } from '@/shared/lib/base64'

/** A transcription being made: cancelling it cancels the transcription. */
export type PendingTranscription = CancellablePromise<string>

/**
 * Resolves when a dictation can be transcribed; rejects with
 * `transcription.not_configured` when no provider is chosen for
 * transcription (E38-16), before the microphone is opened.
 */
export async function dictationReady(): Promise<void> {
  await DictationService.Ready()
}

/**
 * Transcribes a recording by the provider chosen for transcription
 * (E17-14) and answers its plain text, '' when nothing was said. Nothing of
 * it is kept. Cancelling the promise cancels the transcription.
 */
export function transcribeDictation(data: Uint8Array): PendingTranscription {
  return DictationService.Transcribe(toBase64(data))
}

/** The operating system, for where a refused microphone is allowed again. */
export function platform(): Platform {
  if (System.IsMac()) {
    return 'mac'
  }
  return System.IsWindows() ? 'windows' : 'other'
}
