import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  attachBytes,
  attachDropped,
  attachmentLimits,
  attachmentUrl,
  forkConversation,
  modelReads,
  onDropped,
  onPicking,
  pickFiles,
  removeAttachment,
  selectedModel,
  sendMessage,
} from './chat'

const service = vi.hoisted(() => ({
  AttachBytes: vi.fn((name: string, mediaType: string) =>
    Promise.resolve({ name, attachment: { id: 'a1', name, mediaType, size: 3, kind: 'image' } }),
  ),
  AttachmentLimits: vi.fn(() => Promise.resolve({ pasteTextChars: 5000, maxFileBytes: 10, maxMessageBytes: 20 })),
  PickFiles: vi.fn(() => Promise.resolve(null)),
  AttachDropped: vi.fn(() => Promise.resolve(null)),
  RemoveAttachment: vi.fn(() => Promise.resolve()),
  Send: vi.fn(() => Promise.resolve()),
}))
const conversations = vi.hoisted(() => ({
  Fork: vi.fn((_id: string, _index: number, title: string) =>
    Promise.resolve({ id: 'c2', title, pinned: false, tainted: false, updatedAt: '2026-12-03T09:00:00Z' }),
  ),
}))
const models = vi.hoisted(() => ({
  Selection: vi.fn((): Promise<unknown> => Promise.resolve(null)),
}))
const events = vi.hoisted(() => ({ listeners: new Map<string, (event: { data: unknown }) => void>() }))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => service)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice', () => conversations)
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
      ['c1', '', '', refs],
      ['c1', 'hi', '', []],
    ])
  })

  it('registers bytes as base64, against the accepted ids', async () => {
    const result = await attachBytes('', 'image/png', new Uint8Array([0x89, 0x50, 0x4e]), ['x1'])
    expect(service.AttachBytes).toHaveBeenCalledWith('', 'image/png', 'iVBO', ['x1'])
    expect(result.attachment?.id).toBe('a1')
  })

  it('reads the threshold of pasted text', async () => {
    await expect(attachmentLimits()).resolves.toEqual({ pasteTextChars: 5000, maxFileBytes: 10, maxMessageBytes: 20 })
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

  it('claims a drop with the accepted ids, an unknown drop as no result', async () => {
    expect(await attachDropped('drop-1', ['a'])).toEqual([])
    expect(service.AttachDropped).toHaveBeenCalledWith('drop-1', ['a'])
  })

  it('keeps only well-formed drop events', () => {
    const seen: unknown[] = []
    const off = onDropped((d) => seen.push(d))
    const emit = events.listeners.get('attachments:dropped')
    emit?.({ data: { drop: 'drop-1', names: ['a.png'] } })
    emit?.({ data: { drop: 1, names: ['a.png'] } })
    emit?.({ data: null })
    expect(seen).toEqual([{ drop: 'drop-1', names: ['a.png'] }])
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

  it('gives the selected model, or null when none is configured', async () => {
    expect(await selectedModel('c1')).toBeNull()
    models.Selection.mockResolvedValueOnce({
      provider: 'anthropic',
      model: 'claude-sonnet-4-5',
      capabilities: { reads: null },
    })
    expect(await selectedModel('c1')).toEqual({ key: 'anthropic/claude-sonnet-4-5', reads: [] })
  })
})

describe('chat api: forking (ADR 0091)', () => {
  it('forks from the stored position of the answer and returns the copy', async () => {
    await expect(forkConversation('c1', 3, 'Trip (fork)')).resolves.toBe('c2')
    expect(conversations.Fork).toHaveBeenCalledWith('c1', 3, 'Trip (fork)')
  })
})
