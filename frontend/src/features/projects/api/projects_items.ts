import { Events } from '@wailsio/runtime'
import * as ProjectItemsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectitemsservice'

/** The notes, tasks and memories attached to a project (E30-7, ADR 0082). */
export interface ProjectItems {
  notes: { id: string; title: string }[]
  tasks: { id: string; title: string; done: boolean }[]
  memories: { id: string; text: string }[]
}

/** The items of a project; rejects with project.not_found. */
export async function projectItems(id: string): Promise<ProjectItems> {
  const view = await ProjectItemsService.Items(id)
  return {
    notes: (view.notes ?? []).map((n) => ({ id: n.id, title: n.title })),
    tasks: (view.tasks ?? []).map((t) => ({ id: t.id, title: t.title, done: t.done })),
    memories: (view.memories ?? []).map((m) => ({ id: m.id, text: m.text })),
  }
}

/** Calls `listener` whenever a note, a task or a memory may have changed. */
export function onItemsChanged(listener: () => void): () => void {
  const offs = ['notes:changed', 'tasks:changed', 'memories:changed'].map((name) => Events.On(name, listener))
  return () => {
    for (const off of offs) off()
  }
}
