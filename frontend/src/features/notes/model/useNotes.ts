import { useSyncExternalStore } from 'react'
import { listNotes, onNotesChanged } from '../api/notes'
import { parseEntries, type NoteSummary } from './data'

/** Every note, without its body, as the views share them. */
export type NotesState =
  | { status: 'loading' }
  | { status: 'loaded'; notes: NoteSummary[] }
  | { status: 'failed'; error: unknown }

// One copy of the list of notes for every mounted view (side panel, its
// editor): it is fetched when the first view mounts, then again on each
// change signalled by the backend (notes:changed, window focus) or after an
// action; it is dropped when the last view unmounts.
const listeners = new Set<() => void>()
let state: NotesState = { status: 'loading' }
let stop: (() => void) | undefined
let generation = 0

function publish(next: NotesState) {
  state = next
  listeners.forEach((l) => {
    l()
  })
}

/** Fetches the notes again; a later fetch wins over an earlier one. */
export function refreshNotes(): void {
  const current = ++generation
  listNotes()
    .then((data) => {
      if (current === generation) {
        publish({ status: 'loaded', notes: parseEntries(data) ?? [] })
      }
    })
    .catch((error: unknown) => {
      if (current === generation) {
        publish({ status: 'failed', error })
      }
    })
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  if (listeners.size === 1) {
    stop = onNotesChanged(refreshNotes)
    refreshNotes()
  }
  return () => {
    listeners.delete(listener)
    if (listeners.size === 0) {
      stop?.()
      stop = undefined
      generation++
      state = { status: 'loading' }
    }
  }
}

const snapshot = () => state

/** The live list of notes: a new state after every change of a note. */
export function useNotes(): NotesState {
  return useSyncExternalStore(subscribe, snapshot)
}
