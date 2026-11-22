import type { FilePreview } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as FilesService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice'

export type { FilePreview }

/**
 * Reads a text file of the allowed folders for the side panel: a direct
 * action of the user, nothing is sent to the model. A refusal rejects with
 * an error code (files.outside_folders, files.not_text…).
 */
export async function previewFile(path: string): Promise<FilePreview> {
  return FilesService.Preview(path)
}
