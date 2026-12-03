import { useEffect, useRef } from 'react'

/** A page's request, as it posts it: `{kleia: "fetch", id, url}` (ADR 0088). */
export interface PageRequest {
  id: string
  url: string
}

/** The answer to a page's request, posted back as `{kleia: "fetch-result", id, ...}`. */
export type PageReply =
  { ok: true; status: number; contentType: string; body: string; encoding?: 'base64' } | { ok: false; error: string }

/** The longest id and address a request may carry: a longer one is dropped. */
const MAX_ID_LENGTH = 200
const MAX_URL_LENGTH = 4096

/** The request a message holds, or undefined for any other message. */
function parsePageRequest(data: unknown): PageRequest | undefined {
  if (data === null || typeof data !== 'object') {
    return undefined
  }
  const { kleia, id, url } = data as Record<string, unknown>
  if (kleia !== 'fetch' || typeof id !== 'string' || typeof url !== 'string') {
    return undefined
  }
  if (id.length === 0 || id.length > MAX_ID_LENGTH || url.length === 0 || url.length > MAX_URL_LENGTH) {
    return undefined
  }
  return { id, url }
}

interface SandboxedPageProps {
  src: string
  title: string
  className?: string
  /**
   * Answers a request of the page (F7-5). Only a `{kleia: "fetch", id, url}`
   * message from this frame's own window reaches it; anything else is
   * dropped. Without it, the page is heard by no one.
   */
  onRequest?: (request: PageRequest) => Promise<PageReply>
}

/**
 * The frame of F7's page viewer (ADR 0088): a page Kleia serves at `src`,
 * run with `sandbox="allow-scripts"` (an opaque origin: no access to Kleia's
 * document, storage or bindings), and no referrer. Its policy is in the
 * response header Kleia sets, not in the page; never `srcdoc`, which would
 * inherit the main document's policy. The page has no network: it asks the
 * viewer through the message bridge (onRequest), the one message it hears.
 */
export function SandboxedPage({ src, title, className, onRequest }: SandboxedPageProps) {
  const frame = useRef<HTMLIFrameElement>(null)
  const answer = useRef(onRequest)
  useEffect(() => {
    answer.current = onRequest
  }, [onRequest])

  useEffect(() => {
    const receive = (event: MessageEvent) => {
      const own = frame.current?.contentWindow
      // Only this frame's own window: no other frame, no other page.
      if (own == null || event.source !== own || answer.current === undefined) {
        return
      }
      const request = parsePageRequest(event.data)
      if (request === undefined) {
        return
      }
      answer
        .current(request)
        .catch((): PageReply => ({ ok: false, error: 'artifact.fetch_unavailable' }))
        .then((reply) => {
          // An opaque origin has no name to target: '*' is the only one.
          frame.current?.contentWindow?.postMessage({ kleia: 'fetch-result', id: request.id, ...reply }, '*')
        })
        .catch(() => undefined)
    }
    window.addEventListener('message', receive)
    return () => {
      window.removeEventListener('message', receive)
    }
  }, [])

  return (
    <iframe
      ref={frame}
      src={src}
      title={title}
      sandbox="allow-scripts"
      referrerPolicy="no-referrer"
      className={className}
    />
  )
}
