import type { ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { parseResult, type NoteEntry } from '../model/data'
import { NoteCard } from './NoteCard'
import { NoteEntries } from './NoteEntries'

const TOOLS = ['notes.create', 'notes.read', 'notes.update', 'notes.list', 'notes.search'] as const

export interface NoteResultCallbacks {
  /** Opens a note in the side panel. */
  onOpen: (id: string) => void
}

function NoteResults({ notes, onOpen }: { notes: readonly NoteEntry[]; onOpen: (id: string) => void }) {
  const { t } = useTranslation()
  if (notes.length === 0) {
    return <p className="px-3 py-2 text-muted-foreground">{t('notes.none')}</p>
  }
  return <NoteEntries notes={notes} label={t('notes.results', { count: notes.length })} onOpen={onOpen} />
}

/**
 * Views of the notes tools' results, by tool name, for the tool blocks of
 * the chat: a note is a card, a list or a search a compact list; each opens
 * the note in the side panel. A view returns null when the data is not what
 * it expects: the block then shows the text result.
 */
export function noteResultViews({ onOpen }: NoteResultCallbacks): Record<string, (data: unknown) => ReactNode> {
  return Object.fromEntries(
    TOOLS.map((name) => [
      name,
      (data: unknown) => {
        const result = parseResult(name, data)
        if (result === undefined) {
          return null
        }
        return result.kind === 'note' ? (
          <NoteCard note={result.note} onOpen={onOpen} />
        ) : (
          <NoteResults notes={result.notes} onOpen={onOpen} />
        )
      },
    ]),
  )
}
