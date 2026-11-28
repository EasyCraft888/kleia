import type {
  ConstraintsView,
  ConversationToolView,
  GrantView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as SettingsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice'
import * as ProjectService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice'

/** A registered tool with its level in the project (wails.ConversationToolView). */
export type ProjectTool = ConversationToolView

export type { ConstraintsView, GrantView }

/** Every registered tool with its level in the project and under the user's rules (E30-3). */
export async function projectTools(id: string): Promise<ProjectTool[]> {
  return (await ProjectService.Tools(id)) ?? []
}

/** Gives one tool a level in the project; looser than the user's rejects with settings.above_ceiling. */
export async function setProjectToolLevel(id: string, tool: string, level: string): Promise<void> {
  await ProjectService.SetToolLevel(id, tool, level)
}

/** Gives one tool constraints in the project (ADR 0079); null removes them. */
export async function setProjectToolConstraints(
  id: string,
  tool: string,
  constraints: ConstraintsView | null,
): Promise<void> {
  await ProjectService.SetToolConstraints(id, tool, constraints)
}

/** The project's dedicated "even when contaminated" permissions (ADR 0079). */
export async function projectContaminatedGrants(id: string): Promise<GrantView[]> {
  return (await ProjectService.ContaminatedGrants(id)) ?? []
}

/** Replaces the project's dedicated "even when contaminated" permissions. */
export async function setProjectContaminatedGrants(id: string, grants: GrantView[]): Promise<void> {
  await ProjectService.SetContaminatedGrants(id, grants)
}

/** The configured email accounts, for an account constraint. */
export async function emailAccounts(): Promise<string[]> {
  return (await SettingsService.Accounts()) ?? []
}

/** Opens the native folder picker, for a folder constraint: "" when cancelled. */
export async function pickFolder(): Promise<string> {
  return SettingsService.PickFolder()
}
