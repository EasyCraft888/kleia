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

/** Where a page comes from: only a clean page reads by the user's rules, and may save one. */
export type PageOrigin = 'clean' | 'contaminated' | 'unknown'

/** An opening of a page in the viewer: its requests go with its id. */
export interface PageSession {
  id: string
  name: string
  origin: PageOrigin
}

/**
 * Kleia's answer to a request of the page; ask names a host the user has
 * not answered about yet, in punycode for an internationalised name, domain
 * its registrable domain (none for a public suffix such as github.io), and
 * always whether "don't ask again" is offered for it.
 */
export type PageFetchResult =
  | { ok: true; status: number; contentType: string; body: string; encoding?: 'base64' }
  | { ok: false; error: string; ask?: string; domain?: string; always?: boolean }

/** The user's answer about a domain: this opening only, or a rule saved for good. */
export type DomainApproval = 'once' | 'always'

/** A domain the page's opening may read from: by a rule of the user, or allowed this time. */
export interface PageDomain {
  domain: string
  scope: 'rule' | 'once'
}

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
    if (result.ask === undefined) {
      return { ok: false, error }
    }
    return {
      ok: false,
      error,
      ask: result.ask,
      always: result.always === true && result.domain !== undefined,
      ...(result.domain === undefined ? {} : { domain: result.domain }),
    }
  }
  return {
    ok: true,
    status: result.status ?? 0,
    contentType: result.contentType ?? '',
    body: result.body ?? '',
    ...(result.encoding === 'base64' ? { encoding: 'base64' as const } : {}),
  }
}

/** Allows the domain of host: for this opening of the page ('once'), or for good by a rule of the user ('always'). */
export async function approvePageDomain(session: string, host: string, scope: DomainApproval): Promise<void> {
  await ArtifactService.ApproveDomain(session, host, scope)
}

/** The domains the page's opening may read from without asking. */
export async function pageDomains(session: string): Promise<PageDomain[]> {
  const domains = (await ArtifactService.Domains(session)) ?? []
  return domains.map(({ domain, scope }) => ({ domain, scope: scope === 'rule' ? 'rule' : 'once' }))
}

/** Forgets the domain for the page's opening: this time's approval, and the user's rule for it. */
export async function revokePageDomain(session: string, domain: string): Promise<void> {
  await ArtifactService.RevokeDomain(session, domain)
}
