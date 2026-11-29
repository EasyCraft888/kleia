import { describe, expect, it } from 'vitest'
import {
  attachmentsLimitOf,
  attachmentsOf,
  encodedSize,
  keptFiles,
  limitInFileBytes,
  NEAR_LIMIT,
  nearLimit,
  totalSize,
  type Attachment,
} from './attachments'

const digest = '9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08'
const entry = (path: string, size: number) => ({ path, size, sha256: digest })

describe('attachmentsOf', () => {
  it('is undefined for a draft without attachments', () => {
    expect(attachmentsOf({ to: ['bob@example.test'] })).toBeUndefined()
    expect(attachmentsOf({ attachments: [], attachmentFiles: [] })).toBeUndefined()
  })

  it('pairs attachments[i] with attachmentFiles[i], a path given twice included', () => {
    const got = attachmentsOf({
      attachments: ['Q3/report.pdf', '/Users/alice/notes.txt', 'Q3/report.pdf'],
      attachmentFiles: [
        entry('/Users/alice/Q3/report.pdf', 10),
        entry('/Users/alice/notes.txt', 0),
        entry('/Users/alice/Q3/report.pdf', 10),
      ],
    })
    expect(got).toEqual({
      editable: true,
      files: [
        { index: 0, path: '/Users/alice/Q3/report.pdf', name: 'report.pdf', size: 10, downloaded: false },
        { index: 1, path: '/Users/alice/notes.txt', name: 'notes.txt', size: 0, downloaded: false },
        { index: 2, path: '/Users/alice/Q3/report.pdf', name: 'report.pdf', size: 10, downloaded: false },
      ],
    })
  })

  it('names a Windows path by its file name', () => {
    const got = attachmentsOf({ attachments: ['a.pdf'], attachmentFiles: [entry('C:\\Users\\alice\\a.pdf', 1)] })
    expect(got?.files[0]?.name).toBe('a.pdf')
  })

  it('shows lists of other lengths read-only', () => {
    const got = attachmentsOf({
      attachments: ['a.pdf', 'b.pdf'],
      attachmentFiles: [entry('/d/a.pdf', 1)],
    })
    expect(got).toEqual({
      editable: false,
      files: [{ index: 0, path: '/d/a.pdf', name: 'a.pdf', size: 1, downloaded: false }],
    })
  })

  it('shows a malformed entry read-only, with the well-formed ones', () => {
    for (const bad of [null, 'x', { path: '/d/b.pdf' }, { path: '', size: 1 }, { path: '/d/b.pdf', size: -1 }]) {
      const got = attachmentsOf({ attachments: ['a.pdf', 'b.pdf'], attachmentFiles: [entry('/d/a.pdf', 1), bad] })
      expect(got).toEqual({
        editable: false,
        files: [{ index: 0, path: '/d/a.pdf', name: 'a.pdf', size: 1, downloaded: false }],
      })
    }
    // A path that is not a string.
    expect(attachmentsOf({ attachments: [7], attachmentFiles: [entry('/d/a.pdf', 1)] })?.editable).toBe(false)
  })

  it('flags the files Prepare marked downloaded, and only them', () => {
    const got = attachmentsOf({
      attachments: ['report.pdf', '../Downloads/invoice.pdf', 'notes.txt'],
      attachmentFiles: [
        entry('/Users/alice/Documents/report.pdf', 1),
        { ...entry('/Users/alice/Downloads/invoice.pdf', 2), downloaded: true },
        { ...entry('/Users/alice/Documents/notes.txt', 3), downloaded: 'yes' },
      ],
    })
    expect(got?.editable).toBe(true)
    expect(got?.files.map((f) => f.downloaded)).toEqual([false, true, false])
  })

  it('shows the paths as given, read-only, when no file was resolved', () => {
    expect(attachmentsOf({ attachments: ['a.pdf', 3] })).toEqual({
      editable: false,
      files: [{ index: 0, path: 'a.pdf', name: 'a.pdf', size: undefined, downloaded: false }],
    })
  })
})

describe('the sizes', () => {
  const files: Attachment[] = [
    { index: 0, path: '/a', name: 'a', size: 3, downloaded: false },
    { index: 1, path: '/b', name: 'b', size: 4, downloaded: false },
    { index: 2, path: '/c', name: 'c', size: undefined, downloaded: false },
  ]

  it('encodes in base64 without line breaks', () => {
    expect([0, 1, 2, 3, 4, 13631488].map(encodedSize)).toEqual([0, 4, 4, 4, 8, 18175320])
  })

  it('totals the files kept, none when a size is unknown', () => {
    const kept = keptFiles({ files, editable: true }, new Set([1]))
    expect(kept.map((f) => f.name)).toEqual(['a', 'c'])
    expect(totalSize(kept)).toBeUndefined()
    expect(totalSize(files.slice(0, 2))).toBe(7)
    expect(totalSize([])).toBe(0)
  })

  it('is near the limit only over NEAR_LIMIT of it, encoded', () => {
    expect(NEAR_LIMIT).toBe(0.8)
    // 3 + 4 bytes encode to 4 + 8 = 12.
    expect(nearLimit(files, 15)).toBe(false) // 12 = 0.8 × 15
    expect(nearLimit(files, 14)).toBe(true)
    expect(nearLimit(files, undefined)).toBe(false)
    expect(nearLimit([], 1)).toBe(false)
  })

  it('writes the limit in file bytes', () => {
    expect(limitInFileBytes(20971520)).toBe(15728640)
    expect(limitInFileBytes(2233944)).toBe(1675458)
    expect(limitInFileBytes(5)).toBe(3)
  })
})

describe('attachmentsLimitOf', () => {
  it('reads the detail attachmentsLimit, a positive integer in decimal', () => {
    expect(attachmentsLimitOf({ attachmentsLimit: '20971520' })).toBe(20971520)
    for (const raw of ['', '0', '-1', '1e6', '2.5', 'many', '99999999999999999999']) {
      expect(attachmentsLimitOf({ attachmentsLimit: raw })).toBeUndefined()
    }
    expect(attachmentsLimitOf({ from: 'a@x.test' })).toBeUndefined()
    expect(attachmentsLimitOf(null)).toBeUndefined()
  })
})
