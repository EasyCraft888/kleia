import { describe, expect, it } from 'vitest'
import {
  AUDIO_BITS_PER_SECOND,
  autoStopSeconds,
  formatElapsed,
  limitMinutes,
  microphoneProblem,
  recordingLimitSeconds,
  spaced,
} from './dictation'

describe('the rules of the dictation', () => {
  it('stops a recording at the duration limit, or sooner at the size limit', () => {
    expect(recordingLimitSeconds(120, 32 << 20)).toBe(120)
    expect(recordingLimitSeconds(3600, 120_000)).toBe((120_000 * 8) / AUDIO_BITS_PER_SECOND)
    expect(recordingLimitSeconds(0, 0)).toBe(3600)
  })

  it('stops a recording a little before its limit, never at or past it', () => {
    expect(autoStopSeconds(120)).toBe(118)
    expect(autoStopSeconds(30)).toBe(28)
    expect(autoStopSeconds(3)).toBe(1.5)
  })

  it('says the limit in whole minutes, at least one', () => {
    expect(limitMinutes(120)).toBe(2)
    expect(limitMinutes(30)).toBe(1)
    expect(limitMinutes(8388.6)).toBe(139)
  })

  it('shows the elapsed time as m:ss', () => {
    expect(formatElapsed(0)).toBe('0:00')
    expect(formatElapsed(7.9)).toBe('0:07')
    expect(formatElapsed(65)).toBe('1:05')
    expect(formatElapsed(-1)).toBe('0:00')
  })

  it('puts a space before the text only after a character that is not one', () => {
    expect(spaced('', 'Hi')).toBe('Hi')
    expect(spaced('Dear', 'Sir')).toBe(' Sir')
    expect(spaced('Call ', 'Bob')).toBe('Bob')
    expect(spaced('Line\n', 'Next')).toBe('Next')
  })

  it('reads why the microphone cannot be used by the name of its error', () => {
    expect(microphoneProblem(new DOMException('', 'NotAllowedError'))).toBe('denied')
    expect(microphoneProblem(new DOMException('', 'SecurityError'))).toBe('denied')
    expect(microphoneProblem(new DOMException('', 'NotFoundError'))).toBe('missing')
    expect(microphoneProblem(new DOMException('', 'OverconstrainedError'))).toBe('missing')
    expect(microphoneProblem(new DOMException('', 'NotReadableError'))).toBe('busy')
    expect(microphoneProblem(new DOMException('', 'AbortError'))).toBe('busy')
    expect(microphoneProblem(new DOMException('', 'NotSupportedError'))).toBe('failed')
    expect(microphoneProblem('nothing')).toBe('failed')
  })
})
