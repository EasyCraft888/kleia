import type { TFunction } from 'i18next'
import { formatBytes } from '@/shared/lib/format'

export interface FileEntry {
  path: string
  size?: number
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** Arguments of a request, parsed. */
export function parseArgs(raw: unknown): Record<string, unknown> {
  if (typeof raw === 'string') {
    try {
      const parsed: unknown = JSON.parse(raw)
      return isRecord(parsed) ? parsed : {}
    } catch {
      return {}
    }
  }
  return isRecord(raw) ? raw : {}
}

/** Files of a deletion request: `files: [{ path, size }]` or `paths: []`. */
export function filesOf(args: Record<string, unknown>): FileEntry[] {
  const files = args['files']
  if (Array.isArray(files)) {
    return files.flatMap((f: unknown) => {
      if (typeof f === 'string') {
        return [{ path: f }]
      }
      if (isRecord(f) && typeof f['path'] === 'string') {
        return [typeof f['size'] === 'number' ? { path: f['path'], size: f['size'] } : { path: f['path'] }]
      }
      return []
    })
  }
  const paths = args['paths']
  return Array.isArray(paths) ? paths.filter((p): p is string => typeof p === 'string').map((path) => ({ path })) : []
}

export function totalSize(files: readonly FileEntry[]): number {
  return files.reduce((sum, f) => sum + (f.size ?? 0), 0)
}

function text(value: unknown): string {
  if (Array.isArray(value)) {
    return value.map(String).join(', ')
  }
  return typeof value === 'string' || typeof value === 'number' ? String(value) : ''
}

/**
 * Plain-language title of the action, from the tool and its arguments:
 * "Send an email to Julien Morel", "Delete 5 files (1.8 GB)", or "Delete 5
 * files" when no size is known (`paths: []`). A tool without a dedicated
 * sentence gets "Run <tool>".
 */
export function describeAction(
  t: TFunction,
  exists: (key: string) => boolean,
  locale: string,
  tool: string,
  args: Record<string, unknown>,
): string {
  const key = `validation.action.${tool}`
  const files = filesOf(args)
  const params = {
    to: text(args['to']),
    from: text(args['from']),
    path: text(args['path']),
    count: files.length,
    size: formatBytes(totalSize(files), locale),
  }
  // Files given by their paths only: "<key>Unsized", a title without size.
  const unsized = files.length > 0 && files.every((f) => f.size === undefined)
  if (unsized && exists(`${key}Unsized_one`)) {
    return (t as unknown as (k: string, p: object) => string)(`${key}Unsized`, params)
  }
  if (exists(key) || exists(`${key}_one`)) {
    return (t as unknown as (k: string, p: object) => string)(key, params)
  }
  return t('validation.action.generic', { tool })
}

/** Label of the approve button: precise when known ("Approve and send"). */
export function approveLabel(t: TFunction, exists: (key: string) => boolean, tool: string, count: number): string {
  const key = `validation.approveLabel.${tool}`
  if (exists(key) || exists(`${key}_one`)) {
    return (t as unknown as (k: string, p: object) => string)(key, { count })
  }
  return t('validation.approve')
}

/**
 * "Assistant › Docker plugin › email.send" segments, the tool excluded; a
 * sub-agent link reads "sub-agent “research”" (E37-1).
 */
export function chainLabels(t: TFunction, chain: readonly string[]): string[] {
  return chain.map((link) => {
    const [kind, id = ''] = link.split(':', 2)
    switch (kind) {
      case 'agent':
        return t('validation.agent')
      case 'plugin':
        return t('validation.plugin', { name: id })
      case 'subagent':
        return t('validation.subagent', { name: id })
      default:
        return id
    }
  })
}
