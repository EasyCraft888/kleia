import { beforeEach, describe, expect, it, vi } from 'vitest'
import { attachBytes, attachmentUrl, attachPaths, modelReads, onPicking, pickFiles, removeAttachment, sendMessage } from './chat'

const service = vi.hoisted(() => ({
  AttachBytes: vi.fn((name: string, mediaType: string) =>
    Promise.resolve({ id: 'a1', name, mediaType, size: 3, kind: 'image' }),
  ),
  AttachPaths: vi.fn(() => Promise.resolve(null)),
  PickFiles: vi.fn(() => Promise.resolve(null)),
  RemoveAttachment: vi.fn(() => Promise.resolve()),
  Send: vi.fn(() => Promise.resolve()),
}))
const models = vi.hoisted(() => ({
  Selection: vi.fn((): Promise<unknown> => Promise.resolve(null)),
}))
const events = vi.hoisted(() => ({ listeners: new Map<string, (event: { data: unknown }) => void>() }))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => service)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      events.listeners.set(name, listener)
      return () => events.listeners.delete(name)
    },
  },
}))

describe('chat api: attachments (E17-2)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('sends the attachments in order, by id and name, none by default', async () => {
    const refs = [
      { id: 'b', name: 'b.png' },
      { id: 'b', name: 'copy.png' },
      { id: 'a', name: 'a.png' },
    ]
    await sendMessage('c1', '', refs)
    await sendMessage('c1', 'hi')
    expect(service.Send.mock.calls).toEqual([
      ['c1', '', refs],
      ['c1', 'hi', []],
    ])
  })

  it('registers paths, an empty answer as no attachment', async () => {
    expect(await attachPaths(['/tmp/a.png'])).toEqual([])
    expect(service.AttachPaths).toHaveBeenCalledWith(['/tmp/a.png'], [])
  })


  it('registers bytes as base64', async () => {
    const info = await attachBytes('', 'image/png', new Uint8Array([0x89, 0x50, 0x4e]))
    expect(service.AttachBytes).toHaveBeenCalledWith('', 'image/png', 'iVBO')
    expect(info.id).toBe('a1')
  })

  it('reads the bytes through the local asset route, by id', () => {
    expect(attachmentUrl('ab12')).toBe('/attachments/ab12')
    expect(attachmentUrl('ab12', 'Q3 report.pdf')).toBe('/attachments/ab12?name=Q3%20report.pdf')
  })
})

describe('chat api: the composer (E17-4)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('picks files with the accepted ids, a cancelled dialog as no result', async () => {
    expect(await pickFiles('b1', ['a'])).toEqual([])
    expect(service.PickFiles).toHaveBeenCalledWith('b1', ['a'])
  })

  it('removes an attachment by id and name', async () => {
    await removeAttachment('a1', 'copy.png')
    expect(service.RemoveAttachment).toHaveBeenCalledWith('a1', 'copy.png')
  })

  it('keeps only well-formed picking events', () => {
    const seen: unknown[] = []
    const off = onPicking((p) => seen.push(p))
    const emit = events.listeners.get('attachments:picking')
    emit?.({ data: { batch: 'b1', names: ['a.png'] } })
    emit?.({ data: { batch: 'b1', names: [3] } })
    emit?.({ data: null })
    expect(seen).toEqual([{ batch: 'b1', names: ['a.png'] }])
    off()
  })

  it('reads the kinds the selected model reads', async () => {
    expect(await modelReads(undefined)).toBeUndefined()
    expect(models.Selection).toHaveBeenCalledWith('')
    models.Selection.mockResolvedValueOnce({ capabilities: { reads: null } })
    expect(await modelReads('c1')).toEqual([])
    models.Selection.mockResolvedValueOnce({ capabilities: { reads: ['image'] } })
    expect(await modelReads('c1')).toEqual(['image'])
  })
})
