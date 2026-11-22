import { describe, expect, it } from 'vitest'
import { distinctName, imageExtension, isLongText, isUnnamedImage, pasteTime, readClipboard } from './paste'

function data(files: File[], text: string, items = true, html = ''): DataTransfer {
  return {
    files,
    items: items ? files.map((f) => ({ kind: 'file', type: f.type, getAsFile: () => f })) : [],
    getData: (type: string) => ({ 'text/plain': text, 'text/html': html })[type] ?? '',
  } as unknown as DataTransfer
}

describe('readClipboard', () => {
  it('holds nothing without clipboard data', () => {
    expect(readClipboard(null)).toEqual({ files: [], text: '' })
  })

  it('takes the files of the items, or of the file list', () => {
    const file = new File(['a'], 'a.txt')
    expect(readClipboard(data([file], 'hello')).files).toEqual([file])
    expect(readClipboard(data([file], '', false)).files).toEqual([file])
  })

  it('drops a text that only names the pasted files', () => {
    const files = [new File(['a'], 'a.pdf'), new File(['b'], 'b.png')]
    expect(readClipboard(data(files, 'a.pdf\r\nb.png\n')).text).toBe('')
    expect(readClipboard(data(files, 'a.pdf and more')).text).toBe('a.pdf and more')
    expect(readClipboard(data([], 'a.pdf')).text).toBe('a.pdf')
  })

  it('drops the names Finder gives without their extensions', () => {
    const files = [new File(['a'], 'Q3 report.pdf'), new File(['b'], 'photo.png')]
    expect(readClipboard(data(files, 'Q3 report\nphoto')).text).toBe('')
    expect(readClipboard(data(files, 'Q3\nphoto')).text).toBe('Q3\nphoto')
  })

  it('pastes a copy from a spreadsheet or a document as its text, without its picture', () => {
    const picture = new File(['p'], 'image.png', { type: 'image/png' })
    expect(readClipboard(data([picture], 'Q3\t120', true, '<table></table>'))).toEqual({ files: [], text: 'Q3\t120' })
    // A screenshot with some text but no HTML stays an image.
    expect(readClipboard(data([picture], 'see this')).files).toEqual([picture])
    // A file of the disk is kept beside the HTML.
    const file = new File(['a'], 'a.pdf')
    expect(readClipboard(data([picture, file], 'x', true, '<b>x</b>')).files).toEqual([picture, file])
  })
})

describe('pasted names', () => {
  it('counts characters, not UTF-16 units', () => {
    expect(isLongText('🙂🙂', 2)).toBe(false)
    expect(isLongText('abc', 2)).toBe(true)
  })

  it('tells an image of the clipboard from a file of the disk', () => {
    expect(isUnnamedImage(new File([], 'image.png', { type: 'image/png' }))).toBe(true)
    expect(isUnnamedImage(new File([], '', { type: 'image/jpeg' }))).toBe(true)
    expect(isUnnamedImage(new File([], 'holiday.png', { type: 'image/png' }))).toBe(false)
    expect(isUnnamedImage(new File([], 'image.txt', { type: 'text/plain' }))).toBe(false)
  })

  it('names an image after its bytes, then its declared type', () => {
    expect(imageExtension(new Uint8Array([0xff, 0xd8, 0xff, 0xe0]), 'image/png')).toBe('.jpg')
    expect(imageExtension(new TextEncoder().encode('GIF89a'), '')).toBe('.gif')
    expect(imageExtension(new TextEncoder().encode('RIFF\0\0\0\0WEBPVP8 '), '')).toBe('.webp')
    expect(imageExtension(new Uint8Array([1, 2]), 'image/webp; q=1')).toBe('.webp')
    expect(imageExtension(new Uint8Array([1, 2]), 'image/tiff')).toBe('')
  })

  it('formats the time of the paste on 24 hours', () => {
    const at = new Date(2026, 10, 22, 21, 7)
    expect(pasteTime(at, 'en')).toBe('21:07')
    expect(pasteTime(at, 'fr')).toBe('21:07')
  })

  it('keeps the names of the composer distinct', () => {
    const taken = new Set(['notes', 'a.txt'])
    expect(distinctName('notes', taken)).toBe('notes (2)')
    expect(distinctName('a.txt', taken)).toBe('a (2).txt')
    expect(distinctName('a.txt', taken)).toBe('a (3).txt')
    expect(distinctName('b.txt', taken)).toBe('b.txt')
  })
})
