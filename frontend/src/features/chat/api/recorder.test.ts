import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AUDIO_BITS_PER_SECOND } from '../model/dictation'
import { startRecording } from './recorder'

/** A track of the fake microphone: it knows whether it was stopped. */
class FakeTrack {
  stopped = false
  stop() {
    this.stopped = true
  }
}

const tracks: FakeTrack[] = []
const stream = { getTracks: () => tracks }
let supported: string[] = []
let failStart = false

/** MediaRecorder as the webview has it, writing two chunks when stopped. */
class FakeRecorder {
  static instances: FakeRecorder[] = []
  static isTypeSupported(type: string) {
    return supported.includes(type)
  }
  state: 'inactive' | 'recording' = 'inactive'
  ondataavailable: ((event: { data: Blob }) => void) | null = null
  onstop: (() => void) | null = null
  onerror: (() => void) | null = null
  readonly mimeType: string
  constructor(
    readonly stream: unknown,
    readonly options: { mimeType?: string; audioBitsPerSecond?: number },
  ) {
    this.mimeType = options.mimeType ?? 'audio/ogg'
    FakeRecorder.instances.push(this)
  }
  start() {
    if (failStart) {
      throw new DOMException('cannot start', 'NotSupportedError')
    }
    this.state = 'recording'
  }
  stop() {
    this.state = 'inactive'
    this.ondataavailable?.({ data: new Blob([new Uint8Array([1, 2])]) })
    this.ondataavailable?.({ data: new Blob([]) })
    this.ondataavailable?.({ data: new Blob([new Uint8Array([3])]) })
    this.onstop?.()
  }
  fail() {
    this.onerror?.()
  }
  /** The track ends by itself (the microphone unplugged): what was recorded comes, then it stops. */
  end(withSound: boolean) {
    this.state = 'inactive'
    if (withSound) {
      this.ondataavailable?.({ data: new Blob([new Uint8Array([9])]) })
    }
    this.onstop?.()
  }
}

const getUserMedia = vi.fn((): Promise<unknown> => Promise.resolve(stream))

describe('startRecording', () => {
  beforeEach(() => {
    tracks.length = 0
    tracks.push(new FakeTrack(), new FakeTrack())
    supported = ['audio/webm;codecs=opus', 'audio/mp4']
    failStart = false
    FakeRecorder.instances.length = 0
    getUserMedia.mockClear()
    vi.stubGlobal('MediaRecorder', FakeRecorder)
    vi.stubGlobal('navigator', { mediaDevices: { getUserMedia } })
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  const released = () => tracks.every((t) => t.stopped)

  it('records the microphone as WebM/Opus at the fixed bit rate, and hands back its bytes once stopped', async () => {
    const rec = await startRecording()
    expect(getUserMedia).toHaveBeenCalledWith({ audio: true })
    const recorder = FakeRecorder.instances[0]
    expect(recorder?.options).toEqual({ mimeType: 'audio/webm;codecs=opus', audioBitsPerSecond: AUDIO_BITS_PER_SECOND })
    expect(recorder?.state).toBe('recording')
    expect(released()).toBe(false)
    const recorded = await rec.stop()
    expect(Array.from(recorded.data)).toEqual([1, 2, 3])
    expect(recorded.mimeType).toBe('audio/webm;codecs=opus')
    expect(released()).toBe(true)
    // Over: stopping again is refused, cancelling does nothing.
    await expect(rec.stop()).rejects.toMatchObject({ name: 'InvalidStateError' })
    rec.cancel()
  })

  it('falls back to MP4, then to the format of the webview', async () => {
    supported = ['audio/mp4']
    await startRecording()
    expect(FakeRecorder.instances[0]?.options.mimeType).toBe('audio/mp4')
    supported = []
    await startRecording()
    expect(FakeRecorder.instances[1]?.options).toEqual({ audioBitsPerSecond: AUDIO_BITS_PER_SECOND })
  })

  it('cancelled, keeps nothing and releases the microphone', async () => {
    const rec = await startRecording()
    rec.cancel()
    expect(FakeRecorder.instances[0]?.state).toBe('inactive')
    expect(released()).toBe(true)
    rec.cancel()
    await expect(rec.stop()).rejects.toMatchObject({ name: 'InvalidStateError' })
  })

  it('releases the microphone when the recording fails', async () => {
    const rec = await startRecording()
    const recorder = FakeRecorder.instances[0]
    if (recorder === undefined) {
      throw new Error('no recorder')
    }
    recorder.stop = () => {
      recorder.fail()
    }
    await expect(rec.stop()).rejects.toMatchObject({ name: 'NotReadableError' })
    expect(released()).toBe(true)
  })

  it('stopped after the microphone went away, settles at once with what was recorded', async () => {
    const rec = await startRecording()
    FakeRecorder.instances[0]?.end(true)
    expect(released()).toBe(true)
    const recorded = await rec.stop()
    expect(Array.from(recorded.data)).toEqual([9])
  })

  it('stopped after the microphone went away with nothing recorded, fails as not readable', async () => {
    const rec = await startRecording()
    FakeRecorder.instances[0]?.end(false)
    expect(released()).toBe(true)
    await expect(rec.stop()).rejects.toMatchObject({ name: 'NotReadableError' })
  })

  it('releases the microphone when the recorder cannot start', async () => {
    failStart = true
    await expect(startRecording()).rejects.toMatchObject({ name: 'NotSupportedError' })
    expect(released()).toBe(true)
  })

  it('rejects with the DOMException of the microphone', async () => {
    getUserMedia.mockRejectedValueOnce(new DOMException('denied', 'NotAllowedError'))
    await expect(startRecording()).rejects.toMatchObject({ name: 'NotAllowedError' })
  })

  it('rejects as not supported in a webview without recording', async () => {
    vi.stubGlobal('navigator', {})
    await expect(startRecording()).rejects.toMatchObject({ name: 'NotSupportedError' })
  })
})
