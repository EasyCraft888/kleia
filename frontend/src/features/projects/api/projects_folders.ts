import * as ProjectService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice'

/**
 * Replaces the working folders of a project (E30-5); rejects with
 * project.folder_not_allowed, project.folder_protected or
 * project.folder_invalid {folder}.
 */
export async function setProjectFolders(id: string, folders: string[]): Promise<void> {
  await ProjectService.SetFolders(id, folders)
}

/** Opens the system's folder picker: "" when the user cancels. */
export async function pickProjectFolder(): Promise<string> {
  return ProjectService.PickFolder()
}

/**
 * The project's working folders no longer inside the allowed folders:
 * SetFolders refuses a list that still holds one, so the section marks them.
 */
export async function outsideProjectFolders(id: string): Promise<string[]> {
  return (await ProjectService.OutsideFolders(id)) ?? []
}
