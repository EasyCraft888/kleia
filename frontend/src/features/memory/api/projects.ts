import { Events } from '@wailsio/runtime'
import * as ProjectItemsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectitemsservice'
import * as ProjectService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice'
import type { ProjectChoice } from '@/shared/projects'

// The projects a memory can be attached to (ADR 0082): a user action only,
// never the assistant's.

/** Every project, archived ones included, by name. */
export async function listProjectChoices(): Promise<ProjectChoice[]> {
  return ((await ProjectService.List()) ?? []).map((p) => ({ id: p.id, name: p.name }))
}

/** Calls `listener` whenever the projects change. */
export function onProjectsChanged(listener: () => void): () => void {
  return Events.On('projects:changed', listener)
}

/** Attaches a memory to a project, "" for none. */
export async function moveMemoryToProject(id: string, project: string): Promise<void> {
  await ProjectItemsService.MoveMemory(id, project)
}
