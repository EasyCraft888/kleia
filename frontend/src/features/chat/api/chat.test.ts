import { beforeEach, describe, expect, it, vi } from 'vitest'
import { attachBytes, attachmentUrl, attachPaths, sendMessage } from './chat'

const service = vi.hoisted(() => ({
  AttachBytes: vi.fn((name: string, mediaType: string) =>
    Promise.resolve({ id: 'a1', name, mediaType, size: 3, kind: 'image' }),
  ),
  AttachPaths: vi.fn(() => Promise.resolve(null)),
  Send: vi.fn(() => Promise.resolve()),
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => service)

describe('chat api: attachments (E17-2)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('sends the attachment ids in order, none by default', async () => {
    await sendMessage('c1', '', ['b', 'a'])
    await sendMessage('c1', 'hi')
    expect(service.Send.mock.calls).toEqual([
      ['c1', '', ['b', 'a']],
      ['c1', 'hi', []],
    ])
  })

  it('registers paths, an empty answer as no attachment', async () => {
    expect(await attachPaths(['/tmp/a.png'])).toEqual([])
    expect(service.AttachPaths).toHaveBeenCalledWith(['/tmp/a.png'])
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
