/**
 * The frame of F7's page viewer (ADR 0088): a page Kleia serves at `src`,
 * run with `sandbox="allow-scripts"` (an opaque origin: no access to Kleia's
 * document, storage or bindings), and no referrer. Its policy is in the
 * response header Kleia sets, not in the page; never `srcdoc`, which would
 * inherit the main document's policy. The message bridge of F7-5 goes here.
 */
export function SandboxedPage({ src, title, className }: { src: string; title: string; className?: string }) {
  return <iframe src={src} title={title} sandbox="allow-scripts" referrerPolicy="no-referrer" className={className} />
}
