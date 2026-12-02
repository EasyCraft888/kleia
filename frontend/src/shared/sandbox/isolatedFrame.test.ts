import { afterEach, describe, expect, it } from 'vitest'
import { createIsolatedFrame, ISOLATED_FRAME_POLICY, isolatedFrameDocument } from '.'

afterEach(() => {
  document.body.innerHTML = ''
})

describe('isolated frame', () => {
  it('forbids every request in its policy', () => {
    expect(ISOLATED_FRAME_POLICY).toContain("default-src 'none'")
    expect(ISOLATED_FRAME_POLICY).toContain("connect-src 'none'")
    expect(ISOLATED_FRAME_POLICY).not.toMatch(/https?:/)
  })

  it('writes the policy before the script, and keeps the script inside its element', () => {
    const html = isolatedFrameDocument('const end = "</script><img src=x>"')
    expect(html.indexOf('Content-Security-Policy')).toBeLessThan(html.indexOf('<script>'))
    expect(html.match(/<\/script/g)).toHaveLength(1)
  })

  it('is sandboxed without the same origin, and hears only its own window', async () => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    const pending = createIsolatedFrame(container, 'parent.postMessage("ready", "*")', 'engine')
    const frame = container.querySelector('iframe')
    if (!frame?.contentWindow) {
      throw new Error('no frame')
    }
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts')
    expect(frame.getAttribute('title')).toBe('engine')
    expect(frame.srcdoc).toContain(ISOLATED_FRAME_POLICY)

    // jsdom runs no script in the frame: the test posts in its name.
    window.dispatchEvent(new MessageEvent('message', { data: 'ready', source: frame.contentWindow }))
    const isolated = await pending

    const heard: unknown[] = []
    isolated.onMessage((message) => heard.push(message))
    window.dispatchEvent(new MessageEvent('message', { data: 'from elsewhere', source: window }))
    window.dispatchEvent(new MessageEvent('message', { data: 'from the frame', source: frame.contentWindow }))
    expect(heard).toEqual(['from the frame'])

    isolated.post({ type: 'ping' })
    isolated.destroy()
    expect(container.querySelector('iframe')).toBeNull()
    window.dispatchEvent(new MessageEvent('message', { data: 'after', source: frame.contentWindow }))
    expect(heard).toEqual(['from the frame'])
  })
})
