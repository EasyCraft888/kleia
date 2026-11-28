// Notes as the views show them, and the structured results of the notes
// tools (Output.Data), checked at the boundary.

/** A note without its body. */
export interface NoteSummary {
  id: string
  title: string
  /** RFC 3339: the version of the note, sent back with a save. */
  updated: string
  /** The project the note is attached to, "" for none (the views only). */
  project?: string
}

/** A full note. */
export interface NoteItem extends NoteSummary {
  /** Markdown. */
  body: string
}

/** A note of a list: a search hit carries an extract of its body. */
export interface NoteEntry extends NoteSummary {
  snippet?: string
}

/** The data of a notes tool: one note, or a list of them. */
export type NoteResult = { kind: 'note'; note: NoteSummary & { body?: string } } | { kind: 'list'; notes: NoteEntry[] }

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** A note without its body; undefined when it is not one. */
export function parseSummary(value: unknown): NoteSummary | undefined {
  if (
    !isRecord(value) ||
    typeof value['id'] !== 'string' ||
    typeof value['title'] !== 'string' ||
    typeof value['updated'] !== 'string'
  ) {
    return undefined
  }
  const summary: NoteSummary = { id: value['id'], title: value['title'], updated: value['updated'] }
  if (typeof value['project'] === 'string' && value['project'] !== '') {
    summary.project = value['project']
  }
  return summary
}

/** A full note; undefined when it is not one. */
export function parseNote(value: unknown): NoteItem | undefined {
  const summary = parseSummary(value)
  if (summary === undefined || !isRecord(value) || typeof value['body'] !== 'string') {
    return undefined
  }
  return { ...summary, body: value['body'] }
}

function parseEntry(value: unknown): NoteEntry | undefined {
  const summary = parseSummary(value)
  if (summary === undefined || !isRecord(value)) {
    return undefined
  }
  return typeof value['snippet'] === 'string' ? { ...summary, snippet: value['snippet'] } : summary
}

/** A list of notes or hits; undefined when one item is not a note. */
export function parseEntries(value: unknown): NoteEntry[] | undefined {
  if (!Array.isArray(value)) {
    return undefined
  }
  const notes = value.map(parseEntry)
  return notes.every((n) => n !== undefined) ? notes : undefined
}

/**
 * The result of a notes tool: {notes: [...]} for notes.list, {hits: [...]}
 * for notes.search, a note for notes.read (with its body), notes.create and
 * notes.update.
 */
export function parseResult(name: string, data: unknown): NoteResult | undefined {
  if (!isRecord(data)) {
    return undefined
  }
  if (name === 'notes.list' || name === 'notes.search') {
    const notes = parseEntries(data[name === 'notes.list' ? 'notes' : 'hits'])
    return notes === undefined ? undefined : { kind: 'list', notes }
  }
  const note = parseSummary(data)
  if (note === undefined) {
    return undefined
  }
  return { kind: 'note', note: typeof data['body'] === 'string' ? { ...note, body: data['body'] } : note }
}

/** The start of a body, on one line, for a card. */
export function excerpt(body: string, max = 160): string {
  const line = body.replace(/\s+/g, ' ').trim()
  return line.length > max ? `${line.slice(0, max - 1)}…` : line
}
