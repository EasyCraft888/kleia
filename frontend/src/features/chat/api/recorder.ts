import { AUDIO_BITS_PER_SECOND, RECORDING_TYPES } from '../model/dictation'

/** A recording, once stopped: its bytes and their format. */
export interface Recorded {
  data: Uint8Array
  mimeType: string
}

/** A recording of the microphone being made (E17-14). */
export interface Recording {
  /** Stops the recording and hands back its bytes; the microphone is released. */
  stop: () => Promise<Recorded>
  /** Drops the recording; the microphone is released. */
  cancel: () => void
}

function release(stream: MediaStream) {
  stream.getTracks().forEach((track) => {
    track.stop()
  })
}

function supportedType(): string | undefined {
  return RECORDING_TYPES.find((type) => MediaRecorder.isTypeSupported(type))
}

/**
 * Opens the microphone in the webview and starts recording it, as WebM/Opus
 * or else MP4, at a fixed bit rate. The operating system asks the user the
 * first time. It rejects with a DOMException, read by its name
 * (NotAllowedError, NotFoundError, NotReadableError…). Nothing is kept: the
 * bytes live in memory until stopped or cancelled.
 */
export async function startRecording(): Promise<Recording> {
  if (!('mediaDevices' in navigator) || typeof MediaRecorder === 'undefined') {
    throw new DOMException('no recording in this webview', 'NotSupportedError')
  }
  const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
  let recorder: MediaRecorder
  try {
    const mimeType = supportedType()
    recorder = new MediaRecorder(stream, {
      ...(mimeType === undefined ? {} : { mimeType }),
      audioBitsPerSecond: AUDIO_BITS_PER_SECOND,
    })
    recorder.start()
  } catch (error) {
    release(stream)
    throw error
  }
  const chunks: Blob[] = []
  recorder.ondataavailable = (event) => {
    if (event.data.size > 0) {
      chunks.push(event.data)
    }
  }
  // Settles once the recorder is inactive, asked to or by itself (the
  // microphone unplugged, its track ended): the microphone is released then.
  let failed = false
  const ended = new Promise<void>((resolve) => {
    recorder.onstop = () => {
      release(stream)
      resolve()
    }
    recorder.onerror = () => {
      failed = true
      release(stream)
      resolve()
    }
  })
  let over = false
  return {
    stop: async () => {
      if (over) {
        throw new DOMException('the recording is over', 'InvalidStateError')
      }
      over = true
      if (recorder.state !== 'inactive') {
        recorder.stop()
      }
      await ended
      if (failed || chunks.length === 0) {
        throw new DOMException('the recording failed', 'NotReadableError')
      }
      const blob = new Blob(chunks, { type: recorder.mimeType })
      return { data: new Uint8Array(await blob.arrayBuffer()), mimeType: blob.type }
    },
    cancel: () => {
      if (over) {
        return
      }
      over = true
      recorder.ondataavailable = null
      if (recorder.state !== 'inactive') {
        recorder.stop()
      }
      chunks.length = 0
      release(stream)
    },
  }
}
