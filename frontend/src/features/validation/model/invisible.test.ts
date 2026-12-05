import { describe, expect, it } from 'vitest'
import { revealHidden } from './invisible'

const shown = (text: string) =>
  revealHidden(text)
    .map((part) => part.text)
    .join('')

describe('revealHidden', () => {
  it('leaves plain text, line feeds and tabs as they are', () => {
    expect(revealHidden('ls -la\n\tcd é')).toEqual([{ text: 'ls -la\n\tcd é', escaped: false }])
    expect(revealHidden('')).toEqual([{ text: '', escaped: false }])
  })

  it('writes a Trojan Source script with its bidi controls visible', () => {
    // What runs: the comment ends after the RLO, so `rm -rf ~` runs; what a
    // raw view draws: the whole line looks like a comment.
    const script = 'echo safe # ‮ ; rm -rf ~ ⁦ skipped ⁩'
    expect(shown(script)).toBe('echo safe # \\u{202E} ; rm -rf ~ \\u{2066} skipped \\u{2069}')
    expect(revealHidden(script).filter((part) => part.escaped)).toHaveLength(3)
  })

  it('reveals zero-width characters, the byte order mark, controls, separators and tags', () => {
    expect(shown('r​m‏﻿\r\u0007 \u{E0041}x')).toBe(
      'r\\u{200B}m\\u{200F}\\u{FEFF}\\u{000D}\\u{0007}\\u{2028}\\u{E0041}x',
    )
  })
})
