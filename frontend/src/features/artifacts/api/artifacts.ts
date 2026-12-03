import { Events } from '@wailsio/runtime'
import * as ArtifactService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/artifactservice'

/** Whether the file of a card is still there, and its size. */
export async function artifactStatus(path: string): Promise<{ exists: boolean; size: number }> {
  const status = await ArtifactService.Status(path)
  return { exists: status.exists, size: status.size }
}

/** Opens the file in its default application. */
export async function openArtifact(path: string): Promise<void> {
  await ArtifactService.Open(path)
}

/** Shows the file in the system's file manager. */
export async function showArtifactInFolder(path: string): Promise<void> {
  await ArtifactService.ShowInFolder(path)
}

/** The token the viewer asks the page with, at /artifact-view/<token>. */
export async function artifactViewToken(path: string): Promise<string> {
  return ArtifactService.ViewToken(path)
}

/** The event Kleia emits with a path when it rewrites an artifact's file (wails.ArtifactChangedEvent). */
const CHANGED_EVENT = 'artifacts:changed'

/** Calls listener with the path of each artifact file Kleia rewrites; returns the function that stops it. */
export function onArtifactChanged(listener: (path: string) => void): () => void {
  return Events.On(CHANGED_EVENT, (event) => {
    if (typeof event.data === 'string') {
      listener(event.data)
    }
  })
}

/** Where a page comes from: Kleia remembers the hosts of a clean page only. */
export type PageOrigin = 'clean' | 'contaminated' | 'unknown'

/** An opening of a page in the viewer: its requests go with its id. */
export interface PageSession {
  id: string
  name: string
  origin: PageOrigin
}

/** Kleia's answer to a request of the page; ask names a host the user has not answered about yet. */
export type PageFetchResult =
  | { ok: true; status: number; contentType: string; body: string; encoding?: 'base64' }
  | { ok: false; error: string; ask?: string }

const ORIGINS: readonly PageOrigin[] = ['clean', 'contaminated', 'unknown']

/** Opens the page of path in the viewer, for its requests. */
export async function openPageSession(path: string): Promise<PageSession> {
  const session = await ArtifactService.OpenSession(path)
  const origin = ORIGINS.find((known) => known === session.origin) ?? 'unknown'
  return { id: session.id, name: session.name, origin }
}

/** Asks Kleia for a request of the page, in its opening. */
export async function fetchForPage(session: string, url: string): Promise<PageFetchResult> {
  const result = await ArtifactService.Fetch(session, url)
  if (!result.ok) {
    const error = result.error ?? 'artifact.fetch_unavailable'
    return result.ask === undefined ? { ok: false, error } : { ok: false, error, ask: result.ask }
  }
  return {
    ok: true,
    status: result.status ?? 0,
    contentType: result.contentType ?? '',
    body: result.body ?? '',
    ...(result.encoding === 'base64' ? { encoding: 'base64' as const } : {}),
  }
}

/** Allows the page's opening to read from host; remember keeps it for the page. */
export async function approvePageHost(session: string, host: string, remember: boolean): Promise<void> {
  await ArtifactService.ApproveHost(session, host, remember)
}

/** The hosts the page of path may read from without asking. */
export async function pageHosts(path: string): Promise<string[]> {
  return (await ArtifactService.Hosts(path)) ?? []
}

/** Forgets that the page of path may read from host. */
export async function revokePageHost(path: string, host: string): Promise<void> {
  await ArtifactService.RevokeHost(path, host)
}
