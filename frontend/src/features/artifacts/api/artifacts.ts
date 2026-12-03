import * as ArtifactService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/artifactservice'

/** Whether the file of a card is still there, and its size. */
export async function artifactStatus(path: string): Promise<{ exists: boolean; size: number }> {
  const status = await ArtifactService.Status(path)
  return { exists: status.exists, size: status.size }
}

/** Opens the file in its default application. */
export async function openArtifact(path: string): Promise<void> {
  await ArtifactService.Open(path)
}

/** Shows the file in the system's file manager. */
export async function showArtifactInFolder(path: string): Promise<void> {
  await ArtifactService.ShowInFolder(path)
}

/** The token the viewer asks the page with, at /artifact-view/<token>. */
export async function artifactViewToken(path: string): Promise<string> {
  return ArtifactService.ViewToken(path)
}
