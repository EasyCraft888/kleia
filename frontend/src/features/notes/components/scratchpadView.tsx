import { NotebookPen } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatDate } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { createNote } from '../api/notes'
import { parseSummary } from '../model/data'

const TOOLS = ['scratchpad.read', 'scratchpad.write'] as const

export interface ScratchpadResultCallbacks {
  /** Opens a note in the side panel: the one the scratchpad was saved as. */
  onOpen: (id: string) => void
}

/** The scratchpad after a call (Output.Data of scratchpad.read and .write). */
export interface ScratchpadData {
  content: string
  updated: string
  size: number
}

export function parseScratchpad(value: unknown): ScratchpadData | undefined {
  if (typeof value !== 'object' || value === null) {
    return undefined
  }
  const { content, updated, size } = value as Record<string, unknown>
  if (typeof content !== 'string' || typeof updated !== 'string' || typeof size !== 'number') {
    return undefined
  }
  return { content, updated, size }
}

/**
 * The scratchpad under its tool block, which stays folded: its size and an
 * action to keep it as a note. The content is in the block's details.
 */
function ScratchpadActions({ pad, onOpen }: { pad: ScratchpadData; onOpen: (id: string) => void }) {
  const { t, i18n } = useTranslation()
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState<string>()
  const [error, setError] = useState<unknown>()
  const save = async () => {
    setSaving(true)
    setError(undefined)
    try {
      const title = t('scratchpad.noteTitle', { date: formatDate(new Date(pad.updated), i18n.language) })
      const note = parseSummary(await createNote(title, pad.content))
      if (note !== undefined) {
        setSaved(note.id)
        onOpen(note.id)
      }
    } catch (e: unknown) {
      setError(e)
    } finally {
      setSaving(false)
    }
  }
  return (
    <div className="flex items-center gap-2.5 px-3 py-1.5">
      <NotebookPen aria-hidden className="size-3.5 flex-none text-muted-foreground" />
      <span className="min-w-0 flex-1 truncate text-[12px] text-muted-foreground">
        {error === undefined ? t('scratchpad.summary', { count: pad.size }) : <ErrorMessage error={error} />}
      </span>
      {saved === undefined ? (
        <Button size="sm" variant="secondary" disabled={saving} onClick={() => void save()}>
          {saving ? t('scratchpad.saving') : t('scratchpad.saveAsNote')}
        </Button>
      ) : (
        <Button
          size="sm"
          onClick={() => {
            onOpen(saved)
          }}
        >
          {t('notes.openNote')}
        </Button>
      )}
    </div>
  )
}

/**
 * Views of the scratchpad tools' results (ADR 0052), by tool name: a "Save
 * as note" bridge to the notes. Null when the data is not what it expects:
 * the block then shows the text result.
 */
export function scratchpadResultViews({
  onOpen,
}: ScratchpadResultCallbacks): Record<string, (data: unknown) => ReactNode> {
  return Object.fromEntries(
    TOOLS.map((name) => [
      name,
      (data: unknown) => {
        const pad = parseScratchpad(data)
        // An empty scratchpad has nothing to save: the block alone.
        return pad === undefined || pad.content === '' ? null : <ScratchpadActions pad={pad} onOpen={onOpen} />
      },
    ]),
  )
}
