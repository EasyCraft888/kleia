/**
 * The isolated frame of ADR 0087, shared with F7's page viewer: a frame with
 * `sandbox="allow-scripts"` (an opaque origin: no access to Kleia's
 * document, storage or bindings) whose own document carries a
 * Content-Security-Policy that forbids every request.
 *
 * The policy is the barrier, not the sandbox attribute: without
 * `connect-src 'none'`, a sandboxed frame can still post to `/wails/runtime`
 * and call a bound Go method (F11-1 spike). It is never optional.
 */
export const ISOLATED_FRAME_POLICY = [
  "default-src 'none'",
  "script-src 'unsafe-inline' 'unsafe-eval' 'wasm-unsafe-eval' blob:",
  'worker-src blob:',
  "connect-src 'none'",
  'img-src data: blob:',
  "style-src 'unsafe-inline'",
  "form-action 'none'",
  "base-uri 'none'",
].join('; ')

/** The frame's document: the policy, then the script that runs inside it. */
export function isolatedFrameDocument(script: string): string {
  // A script must not close its own element early.
  const safe = script.replaceAll('</script', '<\\/script')
  return [
    '<!doctype html><html><head><meta charset="utf-8">',
    `<meta http-equiv="Content-Security-Policy" content="${ISOLATED_FRAME_POLICY}">`,
    `</head><body><script>${safe}</script></body></html>`,
  ].join('')
}

export interface IsolatedFrame {
  /** Posts a message to the frame's script; transferred buffers move to it. */
  post: (message: unknown, transfer?: Transferable[]) => void
  /** Listens to the messages of this frame only; returns the unsubscribe. */
  onMessage: (listener: (message: unknown) => void) => () => void
  /** Removes the frame: its document and its workers end with it. */
  destroy: () => void
}

/**
 * Creates an isolated frame running `script` in `container`, and resolves
 * once the script posted its first message (it says it is ready).
 */
export function createIsolatedFrame(container: HTMLElement, script: string, title: string): Promise<IsolatedFrame> {
  const frame = document.createElement('iframe')
  frame.setAttribute('sandbox', 'allow-scripts')
  frame.setAttribute('referrerpolicy', 'no-referrer')
  frame.setAttribute('title', title)
  frame.srcdoc = isolatedFrameDocument(script)

  const listeners = new Set<(message: unknown) => void>()
  const receive = (event: MessageEvent) => {
    // Only this frame's own window: no other frame, no other page.
    if (event.source !== frame.contentWindow || frame.contentWindow === null) {
      return
    }
    for (const listener of listeners) {
      listener(event.data)
    }
  }
  window.addEventListener('message', receive)

  const isolated: IsolatedFrame = {
    post: (message, transfer = []) => {
      // An opaque origin has no name to target: '*' is the only one.
      frame.contentWindow?.postMessage(message, '*', transfer)
    },
    onMessage: (listener) => {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
    destroy: () => {
      window.removeEventListener('message', receive)
      listeners.clear()
      frame.remove()
    },
  }
  return new Promise((resolve) => {
    const ready = isolated.onMessage(() => {
      ready()
      resolve(isolated)
    })
    container.appendChild(frame)
  })
}
