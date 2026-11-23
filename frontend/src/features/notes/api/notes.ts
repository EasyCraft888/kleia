import { Browser, Events } from '@wailsio/runtime'
import * as NotesService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/notesservice'

// Direct actions of the user on the notes: no assistant, no validation. A
// refusal rejects with an error code (notes.not_found, notes.invalid,
// notes.conflict). The data is checked by the model (model/data.ts).

/** Every note without its body, the most recently updated first. */
export async function listNotes(): Promise<unknown> {
  return (await NotesService.List()) ?? []
}

/** The notes whose title or body contains the query, whatever its case. */
export async function searchNotes(query: string): Promise<unknown> {
  return (await NotesService.Search(query)) ?? []
}

export async function getNote(id: string): Promise<unknown> {
  return NotesService.Get(id)
}

export async function createNote(title: string, body: string): Promise<unknown> {
  return NotesService.Create(title, body)
}

/**
 * Saves the title and body of a note. `base` is the updated date of the
 * note the editor loaded: a note changed since is refused (notes.conflict)
 * and nothing is written.
 */
export async function updateNote(id: string, title: string, body: string, base: string): Promise<unknown> {
  return NotesService.Update(id, title, body, base)
}

/** Deletes a note for good: its file is removed. */
export async function deleteNote(id: string): Promise<void> {
  await NotesService.Delete(id)
}

/**
 * Calls `listener` when the notes may have changed: the backend signals
 * every write of a note (by the user or the assistant); a hand edit outside
 * the app is caught when the window gets the focus back.
 */
export function onNotesChanged(listener: () => void): () => void {
  const off = Events.On('notes:changed', listener)
  window.addEventListener('focus', listener)
  return () => {
    off()
    window.removeEventListener('focus', listener)
  }
}

/** Opens a link of a note in the system browser, never in the app. */
export function openExternal(url: string): void {
  void Browser.OpenURL(url)
}
