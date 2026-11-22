import { describe, expect, it } from 'vitest'
import { truncateMiddle } from './text'

describe('truncateMiddle', () => {
  it('keeps a text that fits', () => {
    expect(truncateMiddle('photo.png', 9)).toBe('photo.png')
    expect(truncateMiddle('', 4)).toBe('')
  })

  it('cuts the middle, keeping both ends', () => {
    const out = truncateMiddle('quarterly-report-2026-final-version.pdf', 20)
    expect(out).toBe('quarterly…ersion.pdf')
    expect(Array.from(out)).toHaveLength(20)
  })

  it('never cuts a character in two', () => {
    expect(truncateMiddle('😀😀😀😀😀😀', 4)).toBe('😀…😀😀')
  })

  it('degrades to the ellipsis for a tiny limit', () => {
    expect(truncateMiddle('photo.png', 1)).toBe('…')
    expect(truncateMiddle('photo.png', 0)).toBe('')
  })
})
