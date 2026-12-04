import { fileName } from '@/shared/lib/text'

// Structured results of the files tools (Output.Data of files.search and
// files.read), checked at the boundary: untrusted data, shown as data.

/** A file found by files.search; a content match has a line and a snippet. */
export interface FileMatch {
  path: string
  name: string
  size: number
  modified: Date | undefined
  line?: number
  snippet?: string
}

/** A text file read by files.read, or previewed. */
export interface FileContent {
  path: string
  size: number
  content: string
  truncated: boolean
  downloaded: boolean
}

/** What the side panel does with a file (wails.FileKind*). */
export type FileViewKind = 'text' | 'page' | 'image' | 'pdf' | 'other'

/** A file the side panel shows; token serves an image or a PDF. */
export interface FileView {
  path: string
  name: string
  size: number
  kind: FileViewKind
  token?: string
}

/** The route the side panel loads an image or a PDF from (wails.FileViewRoute). */
export function fileViewSource(token: string): string {
  return `/file-view/${encodeURIComponent(token)}`
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function parseMatch(value: unknown): FileMatch | undefined {
  if (!isRecord(value) || typeof value['path'] !== 'string' || typeof value['size'] !== 'number') {
    return undefined
  }
  const path = value['path']
  const modified = typeof value['modified'] === 'string' ? new Date(value['modified']) : undefined
  const match: FileMatch = {
    path,
    name: typeof value['name'] === 'string' && value['name'] !== '' ? value['name'] : fileName(path),
    size: value['size'],
    modified: modified !== undefined && !Number.isNaN(modified.getTime()) ? modified : undefined,
  }
  if (typeof value['line'] === 'number' && value['line'] > 0) {
    match.line = value['line']
  }
  if (typeof value['snippet'] === 'string') {
    match.snippet = value['snippet']
  }
  return match
}

/** The matches of files.search; undefined when the data is not a list of matches. */
export function parseMatches(data: unknown): FileMatch[] | undefined {
  if (!Array.isArray(data)) {
    return undefined
  }
  const matches = data.map(parseMatch)
  return matches.every((m) => m !== undefined) ? matches : undefined
}

/** The file of files.read; undefined when the data is not a read result. */
export function parseContent(data: unknown): FileContent | undefined {
  if (!isRecord(data) || typeof data['path'] !== 'string' || typeof data['content'] !== 'string') {
    return undefined
  }
  return {
    path: data['path'],
    size: typeof data['size'] === 'number' ? data['size'] : data['content'].length,
    content: data['content'],
    truncated: data['truncated'] === true,
    downloaded: data['downloaded'] === true,
  }
}

/** "meeting.txt" of "/Users/me/notes/meeting.txt" (or a Windows path): the shared helper. */
export { fileName }

function lastSeparator(path: string): number {
  return Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'))
}

/** "/Users/me/notes" of "/Users/me/notes/meeting.txt". */
export function folderOf(path: string): string {
  const i = lastSeparator(path)
  return i <= 0 ? path.slice(0, i + 1) : path.slice(0, i)
}
