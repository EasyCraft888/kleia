import { describe, expect, it } from 'vitest'
import { splitBlocks } from './blocks'
import { normalizeMath, repairTail } from './repair'

describe('splitBlocks', () => {
  it('splits at the top-level blocks', () => {
    const source =
      '# Title\n\nA paragraph\non two lines.\n\n- one\n- two\n\n```ts\nconst a = 1\n\nconst b = 2\n```\n\n| a |\n| - |\n| 1 |'
    expect(splitBlocks(source)).toEqual([
      '# Title',
      'A paragraph\non two lines.',
      '- one\n- two',
      '```ts\nconst a = 1\n\nconst b = 2\n```',
      '| a |\n| - |\n| 1 |',
    ])
  })

  it('keeps a $$ formula with blank lines as one block', () => {
    expect(splitBlocks('$$\na\n\nb\n$$\n\nafter')).toEqual(['$$\na\n\nb\n$$', 'after'])
  })

  it('keeps an open fence to the end, as it streams', () => {
    expect(splitBlocks('Intro\n\n```py\nprint(1)\n\nprint(2)')).toEqual(['Intro', '```py\nprint(1)\n\nprint(2)'])
  })

  it('does not split a document with footnotes or reference links', () => {
    const source = 'See [the site][s] and a note[^1].\n\nMore.\n\n[s]: https://example.com\n[^1]: The note.'
    expect(splitBlocks(source)).toEqual([source])
  })

  it('has no block for an empty text', () => {
    expect(splitBlocks('  \n')).toEqual([])
  })
})

describe('repairTail', () => {
  it.each([
    ['an open bold', 'This is **important', 'This is **important**'],
    ['a closed bold', 'This is **done**', 'This is **done**'],
    ['an open code span', 'Run `npm install', 'Run `npm install`'],
    ['an open formula', 'Then $$x^2', 'Then $$x^2$$'],
    ['a link whose address streams', 'See [the docs](https://exa', 'See the docs'],
    ['a dangling opening marker', 'Next: **', 'Next: '],
    ['a dangling closing marker', 'It is **bold**', 'It is **bold**'],
    ['bold inside code', 'Use `a**b` here', 'Use `a**b` here'],
    ['an image whose address streams', 'See ![pixel](https://tra', 'See '],
  ])('closes %s', (_, block, expected) => {
    expect(repairTail(block)).toBe(expected)
  })

  it('leaves a fence alone: the parser runs it to the end', () => {
    expect(repairTail('```ts\nconst a = `x')).toBe('```ts\nconst a = `x')
  })

  it('appends nothing inside an open fence in a list item', () => {
    expect(repairTail('1. Run:\n   ```sh\n   ls -la')).toBe('1. Run:\n   ```sh\n   ls -la')
    expect(repairTail('1. Do:\n   ```')).toBe('1. Do:\n   ```')
    expect(repairTail('- ```py\n  f(**kw')).toBe('- ```py\n  f(**kw')
  })

  it('does not count markers inside closed fenced code', () => {
    const block = '1. Define:\n   ```py\n   def f(**kwargs): pass\n   ```\n2. Then call it'
    expect(repairTail(block)).toBe(block)
    expect(repairTail('1. Define:\n   ```py\n   x = `\n   ```')).toBe('1. Define:\n   ```py\n   x = `\n   ```')
  })
})

describe('normalizeMath', () => {
  it('turns \\( \\) and \\[ \\] into $$ math', () => {
    expect(normalizeMath('Inline \\(a+b\\) and\n\\[\n\\sum x\n\\]')).toBe('Inline $$a+b$$ and\n\n$$\n\\sum x\n$$\n')
  })

  it('leaves escaped brackets as text', () => {
    expect(normalizeMath('Options are \\[optional\\] and \\[x\\], see \\[1\\].')).toBe(
      'Options are \\[optional\\] and \\[x\\], see \\[1\\].',
    )
    expect(normalizeMath('Solve \\[x^2 = 4\\]')).toBe('Solve \n$$\nx^2 = 4\n$$\n')
  })

  it('leaves indented code and multi-backtick spans alone', () => {
    expect(normalizeMath('Text\n\n    \\(raw\\)\n')).toBe('Text\n\n    \\(raw\\)\n')
    expect(normalizeMath('Use `` a ` \\(b\\) `` here')).toBe('Use `` a ` \\(b\\) `` here')
  })

  it('leaves code and single dollars alone', () => {
    expect(normalizeMath('Costs $5 and $10, `\\(x\\)`')).toBe('Costs $5 and $10, `\\(x\\)`')
    expect(normalizeMath('```tex\n\\[a\\]\n```')).toBe('```tex\n\\[a\\]\n```')
  })
})
