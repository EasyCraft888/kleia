import { describe, expect, it } from 'vitest'
import { parseWebSearchResults, safeHttpUrl } from './results'

describe('parseWebSearchResults', () => {
  it('keeps the results of valid data, and only their fields', () => {
    const data = { results: [{ title: 'Go', url: 'https://example.org', snippet: 'A guide.', extra: 1 }] }
    expect(parseWebSearchResults(data)).toEqual([{ title: 'Go', url: 'https://example.org', snippet: 'A guide.' }])
    expect(parseWebSearchResults({ results: [] })).toEqual([])
  })

  it.each([
    ['missing', undefined],
    ['null', null],
    ['a text', 'results'],
    ['an array', []],
    ['no results', {}],
    ['results not a list', { results: 'x' }],
    ['a result without its snippet', { results: [{ title: 'Go', url: 'https://example.org' }] }],
    ['a result not an object', { results: ['Go'] }],
  ])('rejects data %s', (_name, data) => {
    expect(parseWebSearchResults(data)).toBeNull()
  })
})

describe('safeHttpUrl', () => {
  it.each(['https://example.org/a', 'http://example.org', 'HTTPS://EXAMPLE.ORG'])('accepts %s', (link) => {
    expect(safeHttpUrl(link)).not.toBeNull()
  })

  it.each([
    'javascript:alert(1)',
    'file:///etc/passwd',
    'data:text/html,x',
    '/relative',
    'not a url',
    'mailto:a@b.c',
    'http:example.org',
    'https:///path',
  ])('rejects %s', (link) => {
    expect(safeHttpUrl(link)).toBeNull()
  })
})
