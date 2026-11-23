import { useCallback, useEffect, useState } from 'react'
import { DiscardDialog } from './DiscardDialog'
import type { LeaveGuard } from './guard'
import { NoteBrowser } from './NoteBrowser'
import { NoteEditor } from './NoteEditor'

/** A note to open in the panel; each request has a new `seq`. */
export interface NoteRequest {
  id: string
  seq: number
}

export interface NotesPanelProps {
  /** A note to open, from a result in the thread. */
  request?: NoteRequest | undefined
  /**
   * Receives the guard the shell runs before it closes or replaces the
   * panel: defined while the editor holds unsaved changes.
   */
  onGuardChange?: (guard: LeaveGuard | undefined) => void
}

type Open = { kind: 'list' } | { kind: 'new' } | { kind: 'note'; id: string }

/**
 * Content of the side panel for the notes: the list with its search, and
 * the editor of one note. Unsaved changes are never dropped without asking.
 */
export function NotesPanel({ request, onGuardChange }: NotesPanelProps) {
  const [open, setOpen] = useState<Open>(
    request === undefined ? { kind: 'list' } : { kind: 'note', id: request.id },
  )
  const [dirty, setDirty] = useState(false)
  const [pending, setPending] = useState<(() => void) | undefined>(undefined)

  const guard = useCallback<LeaveGuard>(
    (proceed) => {
      if (dirty) {
        setPending(() => proceed)
      } else {
        proceed()
      }
    },
    [dirty],
  )
  const go = (next: Open) => {
    guard(() => {
      setDirty(false)
      setOpen(next)
    })
  }

  useEffect(() => {
    onGuardChange?.(dirty ? guard : undefined)
  }, [dirty, guard, onGuardChange])
  useEffect(
    () => () => {
      onGuardChange?.(undefined)
    },
    [onGuardChange],
  )

  // A note asked for from the thread, once per request, unless it is the
  // one being edited.
  const [handled, setHandled] = useState(request?.seq)
  if (request !== undefined && request.seq !== handled) {
    setHandled(request.seq)
    if (open.kind !== 'note' || open.id !== request.id) {
      go({ kind: 'note', id: request.id })
    }
  }

  return (
    <>
      {open.kind === 'list' ? (
        <NoteBrowser
          onOpen={(id) => {
            go({ kind: 'note', id })
          }}
          onNew={() => {
            go({ kind: 'new' })
          }}
        />
      ) : (
        <NoteEditor
          key={open.kind === 'note' ? open.id : 'new'}
          id={open.kind === 'note' ? open.id : undefined}
          onBack={() => {
            go({ kind: 'list' })
          }}
          onDeleted={() => {
            setDirty(false)
            setOpen({ kind: 'list' })
          }}
          onDirtyChange={setDirty}
          confirmDiscard={guard}
        />
      )}
      <DiscardDialog
        open={pending !== undefined}
        onKeep={() => {
          setPending(undefined)
        }}
        onDiscard={() => {
          const proceed = pending
          setPending(undefined)
          proceed?.()
        }}
      />
    </>
  )
}
