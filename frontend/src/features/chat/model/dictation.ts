/**
 * The pure rules of the dictation (E17-14): what the recorder asks the
 * webview for, when a recording stops by itself, how the text goes into the
 * field, and how a microphone that cannot be used is explained.
 */

/** The bit rate asked of MediaRecorder, fixed: it bounds the size of a recording. */
export const AUDIO_BITS_PER_SECOND = 32_000

/** The recording formats asked for, in order: WebM/Opus (Chromium, WebView2, WebKitGTK), then MP4 (WKWebView). */
export const RECORDING_TYPES = ['audio/webm;codecs=opus', 'audio/mp4'] as const

/** The duration limit of audio until Kleia tells its setting (attachments.max_audio_minutes). */
export const DEFAULT_MAX_AUDIO_SECONDS = 3600

/**
 * The longest a recording may last, in seconds: the duration limit of audio,
 * and the per-file size limit at the fixed bit rate.
 */
export function recordingLimitSeconds(maxAudioSeconds: number, maxFileBytes: number): number {
  const byDuration = maxAudioSeconds > 0 ? maxAudioSeconds : DEFAULT_MAX_AUDIO_SECONDS
  const bySize = maxFileBytes > 0 ? (maxFileBytes * 8) / AUDIO_BITS_PER_SECOND : Infinity
  return Math.min(byDuration, bySize)
}

/** How long before the limit a recording stops by itself, in seconds: what the recorder adds stays under it. */
export const AUTO_STOP_MARGIN_SECONDS = 2

/**
 * When a recording of at most `limitSeconds` stops by itself: the margin
 * before the limit, or half the limit when it is too short for the margin.
 */
export function autoStopSeconds(limitSeconds: number): number {
  return limitSeconds > 2 * AUTO_STOP_MARGIN_SECONDS ? limitSeconds - AUTO_STOP_MARGIN_SECONDS : limitSeconds / 2
}

/** A limit in seconds, as the notice says it: whole minutes, at least one. */
export function limitMinutes(seconds: number): number {
  return Math.max(1, Math.floor(seconds / 60))
}

/** The elapsed time of a recording, m:ss. */
export function formatElapsed(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  return `${String(Math.floor(s / 60))}:${String(s % 60).padStart(2, '0')}`
}

/**
 * The dictated text as it goes in after `before` (the text before the
 * cursor): after a space only when the character before is not one.
 */
export function spaced(before: string, text: string): string {
  return before === '' || /\s$/.test(before) ? text : ` ${text}`
}

/** The operating systems whose settings the refusal names. */
export type Platform = 'mac' | 'windows' | 'other'

/** Why the microphone cannot be used, as the composer explains it. */
export type MicrophoneProblem = 'denied' | 'missing' | 'busy' | 'failed'

/** Reads the rejection of the recorder by its DOMException name. */
export function microphoneProblem(error: unknown): MicrophoneProblem {
  const name = error instanceof DOMException || error instanceof Error ? error.name : ''
  switch (name) {
    case 'NotAllowedError':
    case 'SecurityError':
      return 'denied'
    case 'NotFoundError':
    case 'OverconstrainedError':
      return 'missing'
    case 'NotReadableError':
    case 'AbortError':
      return 'busy'
    default:
      return 'failed'
  }
}
