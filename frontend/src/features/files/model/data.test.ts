import { describe, expect, it } from 'vitest'
import { fileName, folderOf, parseContent, parseMatches } from './data'

describe('parseMatches', () => {
  it('reads the matches of files.search', () => {
    expect(
      parseMatches([
        { path: '/a/b.txt', name: 'b.txt', size: 3, modified: '2026-11-20T12:00:00Z', line: 2, snippet: 'x' },
        { path: 'C:\\docs\\c.md', size: 0, modified: 'not a date' },
      ]),
    ).toEqual([
      { path: '/a/b.txt', name: 'b.txt', size: 3, modified: new Date('2026-11-20T12:00:00Z'), line: 2, snippet: 'x' },
      { path: 'C:\\docs\\c.md', name: 'c.md', size: 0, modified: undefined },
    ])
  })

  it('refuses data that is not a list of matches', () => {
    expect(parseMatches('a.txt')).toBeUndefined()
    expect(parseMatches([{ path: 1 }])).toBeUndefined()
    expect(parseMatches([null])).toBeUndefined()
  })
})

describe('parseContent', () => {
  it('reads the result of files.read', () => {
    expect(parseContent({ path: '/a.txt', content: 'hi' })).toEqual({
      path: '/a.txt',
      size: 2,
      content: 'hi',
      truncated: false,
      downloaded: false,
    })
  })

  it('refuses data that is not a read result', () => {
    expect(parseContent([])).toBeUndefined()
    expect(parseContent({ path: '/a.txt' })).toBeUndefined()
  })
})

describe('paths', () => {
  it('splits a path into its folder and its name', () => {
    expect(fileName('/Users/me/notes/meeting.txt')).toBe('meeting.txt')
    expect(folderOf('/Users/me/notes/meeting.txt')).toBe('/Users/me/notes')
    expect(folderOf('/meeting.txt')).toBe('/')
    expect(folderOf('C:\\docs\\a.txt')).toBe('C:\\docs')
    expect(folderOf('a.txt')).toBe('')
  })
})
