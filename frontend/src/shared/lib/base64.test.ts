import { describe, expect, it } from 'vitest'
import { fromBase64, toBase64 } from './base64'

describe('base64', () => {
  it('goes there and back, past one chunk', () => {
    const bytes = new Uint8Array(70_000).map((_, index) => index % 256)
    const text = toBase64(bytes)
    expect(text.startsWith('AAECAwQF')).toBe(true)
    expect(fromBase64(text)).toEqual(bytes)
  })

  it('reads null as no byte', () => {
    expect(fromBase64(null)).toEqual(new Uint8Array(0))
  })
})
