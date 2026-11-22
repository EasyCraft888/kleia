import { describe, expect, it } from 'vitest'
import { excerpt, parseEntries, parseNote, parseResult, parseSummary } from './data'

const summary = { id: 'n1', title: 'Garden', created: '2026-11-01T08:00:00Z', updated: '2026-11-20T10:00:00Z' }

describe('notes data', () => {
  it('reads a summary and a full note', () => {
    expect(parseSummary(summary)).toEqual({ id: 'n1', title: 'Garden', updated: '2026-11-20T10:00:00Z' })
    expect(parseNote({ ...summary, body: 'x' })?.body).toBe('x')
    expect(parseNote(summary)).toBeUndefined()
    expect(parseSummary({ id: 'n1', title: 'Garden' })).toBeUndefined()
    expect(parseSummary(null)).toBeUndefined()
  })

  it('reads lists of notes and hits, refusing a list with an item that is not a note', () => {
    expect(parseEntries([summary, { ...summary, id: 'n2', snippet: 'tulips' }])).toEqual([
      { id: 'n1', title: 'Garden', updated: '2026-11-20T10:00:00Z' },
      { id: 'n2', title: 'Garden', updated: '2026-11-20T10:00:00Z', snippet: 'tulips' },
    ])
    expect(parseEntries([summary, 3])).toBeUndefined()
    expect(parseEntries('no')).toBeUndefined()
  })

  it('reads the result of every notes tool', () => {
    expect(parseResult('notes.list', { notes: [summary] })).toMatchObject({ kind: 'list', notes: [{ id: 'n1' }] })
    expect(parseResult('notes.search', { hits: [{ ...summary, snippet: 's' }] })).toMatchObject({
      kind: 'list',
      notes: [{ snippet: 's' }],
    })
    expect(parseResult('notes.read', { ...summary, body: 'b' })).toMatchObject({ kind: 'note', note: { body: 'b' } })
    expect(parseResult('notes.create', summary)).toEqual({ kind: 'note', note: parseSummary(summary) })
    expect(parseResult('notes.update', { id: 1 })).toBeUndefined()
    expect(parseResult('notes.list', { notes: 'no' })).toBeUndefined()
    expect(parseResult('notes.read', 'no')).toBeUndefined()
  })

  it('shortens a body to one line', () => {
    expect(excerpt('# Plan\n\nPlant  the tulips.')).toBe('# Plan Plant the tulips.')
    expect(excerpt('abcdef', 4)).toBe('abc…')
  })
})
