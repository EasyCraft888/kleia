import { fileName } from '@/shared/lib/text'

/**
 * The attachments of an email.send draft (E46-3, ADR 0085): the paths the
 * model gave in `attachments`, and the files Prepare resolved from them in
 * `attachmentFiles`, aligned by index.
 */
export interface Attachment {
  /** Its index in `attachments`: unchecking it drops that index. */
  index: number
  /** The full path Prepare resolved. */
  path: string
  name: string
  /** The file's own bytes; undefined when Prepare's entry is unreadable. */
  size: number | undefined
  /** Prepare found the file came from the Internet (E46-4): the view flags it. */
  downloaded: boolean
}

export interface Attachments {
  files: Attachment[]
  /**
   * Whether the user may uncheck a file: only when every path of
   * `attachments` has its entry, the lists aligned. Otherwise the list is
   * shown read-only: removing an index could drop another file.
   */
  editable: boolean
}

/** The view warns once the encoded total is over this share of the account's limit. */
export const NEAR_LIMIT = 0.8

interface FileEntry {
  path: string
  size: number
  downloaded: boolean
}

function fileEntry(value: unknown): FileEntry | undefined {
  if (typeof value !== 'object' || value === null) {
    return undefined
  }
  const { path, size, downloaded } = value as Record<string, unknown>
  if (typeof path !== 'string' || path === '' || typeof size !== 'number' || !Number.isInteger(size) || size < 0) {
    return undefined
  }
  return { path, size, downloaded: downloaded === true }
}

/**
 * The attachments of a draft's arguments, undefined when it has none.
 * `attachments[i]` pairs with `attachmentFiles[i]`, a file marked
 * `downloaded: true` by Prepare flagged downloaded (E46-4); lists of other lengths
 * or with a malformed entry are shown read-only: the files Prepare
 * resolved, or the paths as given when it resolved none.
 */
export function attachmentsOf(args: Record<string, unknown>): Attachments | undefined {
  const given = Array.isArray(args['attachments']) ? (args['attachments'] as unknown[]) : []
  const raw = Array.isArray(args['attachmentFiles']) ? (args['attachmentFiles'] as unknown[]) : []
  if (given.length === 0 && raw.length === 0) {
    return undefined
  }
  const entries = raw.map(fileEntry)
  const aligned =
    given.length === raw.length && given.every((p) => typeof p === 'string') && entries.every((e) => e !== undefined)
  const valid = entries.filter((e): e is FileEntry => e !== undefined)
  const files: Attachment[] =
    valid.length > 0
      ? valid.map((e, index) => ({
          index,
          path: e.path,
          name: fileName(e.path),
          size: e.size,
          downloaded: e.downloaded,
        }))
      : given
          .filter((p): p is string => typeof p === 'string')
          .map((path, index) => ({ index, path, name: fileName(path), size: undefined, downloaded: false }))
  return { files, editable: aligned }
}

/** The size of n bytes in base64, without line breaks: what the account's limit counts. */
export function encodedSize(n: number): number {
  return 4 * Math.ceil(n / 3)
}

/** The account's limit on the encoded attachments, from the approval detail attachmentsLimit. */
export function attachmentsLimitOf(details: Readonly<Record<string, string | undefined>> | null | undefined) {
  const raw = details?.['attachmentsLimit'] ?? ''
  const limit = /^\d+$/.test(raw) ? Number(raw) : NaN
  return Number.isSafeInteger(limit) && limit > 0 ? limit : undefined
}

/** The files the user keeps: every file but the unchecked ones. */
export function keptFiles(attachments: Attachments, removed: ReadonlySet<number>): Attachment[] {
  return attachments.files.filter((f) => !removed.has(f.index))
}

/** The total of the files kept, in their own bytes; undefined when a size is unknown. */
export function totalSize(files: readonly Attachment[]): number | undefined {
  let total = 0
  for (const f of files) {
    if (f.size === undefined) {
      return undefined
    }
    total += f.size
  }
  return total
}

/** Whether files of these sizes, once encoded, weigh more than NEAR_LIMIT of the limit; never without one. */
export function nearLimit(files: readonly Attachment[], limit: number | undefined): boolean {
  if (limit === undefined) {
    return false
  }
  return files.reduce((sum, f) => sum + encodedSize(f.size ?? 0), 0) > NEAR_LIMIT * limit
}

/** The files a limit allows, as the view writes it: the encoded limit in file bytes. */
export function limitInFileBytes(limit: number): number {
  return Math.floor((limit * 3) / 4)
}
