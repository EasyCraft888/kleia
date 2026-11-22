import { describe, expect, it } from 'vitest'
import { formatAmount, formatBytes, formatCompact, formatDuration, formatListDate, formatSeconds } from './format'

const now = new Date(2026, 10, 21, 15, 0) // Saturday 21 Nov 2026

describe('formatListDate', () => {
  it('shows the time today', () => {
    expect(formatListDate(new Date(2026, 10, 21, 9, 20), now, 'en')).toBe('09:20')
    expect(formatListDate(new Date(2026, 10, 21, 9, 20), now, 'fr')).toBe('09:20')
  })
  it('says yesterday', () => {
    expect(formatListDate(new Date(2026, 10, 20, 22, 0), now, 'en')).toBe('yesterday')
    expect(formatListDate(new Date(2026, 10, 20, 22, 0), now, 'fr')).toBe('hier')
  })
  it('shows the weekday within the week', () => {
    expect(formatListDate(new Date(2026, 10, 16, 8, 0), now, 'en')).toBe('Mon')
    expect(formatListDate(new Date(2026, 10, 16, 8, 0), now, 'fr')).toBe('lun.')
  })
  it('shows a short date beyond', () => {
    expect(formatListDate(new Date(2026, 10, 2), now, 'en')).toBe('Nov 2')
    expect(formatListDate(new Date(2026, 10, 2), now, 'fr')).toBe('2 nov.')
  })
})

describe('numbers', () => {
  it('formats tokens, amounts and durations per locale', () => {
    expect(formatCompact(18400, 'en')).toBe('18.4K')
    expect(formatCompact(18400, 'fr')).toBe('18,4 k')
    expect(formatAmount(0.21, 'EUR', 'en')).toBe('€0.21')
    expect(formatAmount(0.21, 'EUR', 'fr')).toBe('0,21 €')
    expect(formatSeconds(400, 'en')).toBe('0.4 s')
    expect(formatSeconds(400, 'fr')).toBe('0,4 s')
  })
})

describe('formatBytes', () => {
  it('uses decimal units by default, binary ones on demand', () => {
    expect(formatBytes(1200, 'en')).toBe('1.2 kB')
    expect(formatBytes(33554432, 'en', { binary: true })).toBe('32 MB')
    expect(formatBytes(1048576, 'fr', { binary: true })).toBe('1\u202fMo')
  })
})

describe('formatDuration', () => {
  it('writes a length as a clock', () => {
    expect(formatDuration(0)).toBe('0:00')
    expect(formatDuration(65.4)).toBe('1:05')
    expect(formatDuration(3729)).toBe('1:02:09')
    expect(formatDuration(-3)).toBe('0:00')
  })
})
