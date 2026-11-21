import { describe, expect, it } from 'vitest'
import { formatCount, formatDay, formatMonth, formatPercent, formatShortMonth, shiftMonth } from './month'

describe('months', () => {
  it('shifts across years', () => {
    expect(shiftMonth('2026-01', -1)).toBe('2025-12')
    expect(shiftMonth('2026-12', 1)).toBe('2027-01')
  })

  it('formats for the locale, whatever the time zone', () => {
    expect(formatMonth('2026-11', 'fr')).toBe('novembre 2026')
    expect(formatShortMonth('2026-11', 'en')).toBe('Nov')
    expect(formatDay('2026-11-01', 'en')).toBe('November 1')
    expect(formatPercent(0.8, 'en')).toBe('80%')
    expect(formatCount(1200, 'en')).toBe('1,200')
  })

  it('rounds a percentage down, so a budget not exceeded never reads 100%', () => {
    expect(formatPercent(0.9975, 'en')).toBe('99%')
    expect(formatPercent(0.995, 'en')).toBe('99%')
    expect(formatPercent(0.29, 'en')).toBe('29%')
    expect(formatPercent(1, 'en')).toBe('100%')
  })
})
