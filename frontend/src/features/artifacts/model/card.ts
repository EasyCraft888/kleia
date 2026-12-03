/** The kinds of artifact (ADR 0088). */
export const ARTIFACT_KINDS = ['page', 'spreadsheet', 'document', 'presentation'] as const

export type ArtifactKind = (typeof ARTIFACT_KINDS)[number]

/** The structured result of artifact.create and artifact.update (artifact.Card), for the thread. */
export interface ArtifactCardData {
  /** The record's id; empty in incognito. */
  id: string
  path: string
  name: string
  kind: ArtifactKind
  size: number
  /** The call changed this existing artifact in place (artifact.update). */
  changed: boolean
}

const isKind = (value: unknown): value is ArtifactKind => ARTIFACT_KINDS.some((kind) => kind === value)

/** The card of a result, or undefined when the data is not one. */
export function parseArtifactCard(data: unknown): ArtifactCardData | undefined {
  if (data === null || typeof data !== 'object') {
    return undefined
  }
  const record = data as Record<string, unknown>
  const { id, path, name, kind, size, changed } = record
  if (typeof path !== 'string' || typeof name !== 'string' || !isKind(kind) || typeof size !== 'number') {
    return undefined
  }
  return { id: typeof id === 'string' ? id : '', path, name, kind, size, changed: changed === true }
}

/** The route the viewer's frame loads a page from (wails.ArtifactViewRoute). */
export function artifactViewSource(token: string): string {
  return `/artifact-view/${encodeURIComponent(token)}`
}
