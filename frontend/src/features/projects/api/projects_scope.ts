import * as SettingsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice'
import * as KnowledgeService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice'
import * as ProjectService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice'

/** A named search scope of the user (Settings › Semantic search). */
export interface SearchScope {
  id: string
  name: string
  /** The user's default scope, searched when a project names none. */
  default: boolean
}

/** The user's search scopes, the default one flagged. */
export async function searchScopes(): Promise<SearchScope[]> {
  return (await SettingsService.Scopes()) ?? []
}

/** Names the project's search scope, "" for the user's default (E30-4). */
export async function setProjectScope(id: string, scope: string): Promise<void> {
  await ProjectService.SetScope(id, scope)
}

/**
 * Creates an empty scope named after the project, edited in Settings ›
 * Semantic search, and names it the project's.
 */
export async function createProjectScope(id: string, name: string): Promise<void> {
  const created = await KnowledgeService.CreateScope(name)
  await ProjectService.SetScope(id, created.id)
}
