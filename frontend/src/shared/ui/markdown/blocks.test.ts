import { describe, expect, it } from 'vitest'
import { splitBlocks } from './blocks'
import { normalizeMath, repairTail } from './repair'

describe('splitBlocks', () => {
  it('splits at the top-level blocks', () => {
    const source = '# Title\n\nA paragraph\non two lines.\n\n- one\n- two\n\n```ts\nconst a = 1\n\nconst b = 2\n```\n\n| a |\n| - |\n| 1 |'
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
  ])('closes %s', (_, block, expected) => {
    expect(repairTail(block)).toBe(expected)
  })

  it('leaves a fence alone: the parser runs it to the end', () => {
    expect(repairTail('```ts\nconst a = `x')).toBe('```ts\nconst a = `x')
  })
})

describe('normalizeMath', () => {
  it('turns \\( \\) and \\[ \\] into $$ math', () => {
    expect(normalizeMath('Inline \\(a+b\\) and\n\\[\n\\sum x\n\\]')).toBe('Inline $$a+b$$ and\n\n$$\n\\sum x\n$$\n')
  })

  it('leaves code and single dollars alone', () => {
    expect(normalizeMath('Costs $5 and $10, `\\(x\\)`')).toBe('Costs $5 and $10, `\\(x\\)`')
    expect(normalizeMath('```tex\n\\[a\\]\n```')).toBe('```tex\n\\[a\\]\n```')
  })
})
