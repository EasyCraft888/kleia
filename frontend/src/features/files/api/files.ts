import { Browser } from '@wailsio/runtime'
import type { FilePreview } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as FilesService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice'
import type { FileView, FileViewKind } from '../model/data'

export type { FilePreview }

const KINDS: readonly FileViewKind[] = ['text', 'page', 'image', 'pdf', 'other']

/**
 * What the side panel does with a file of the allowed folders, decided by
 * Kleia from the file itself; an unexpected kind is opened in its
 * application. A refusal rejects with an error code (files.outside_folders…).
 */
export async function viewFile(path: string): Promise<FileView> {
  const view = await FilesService.View(path)
  const kind = KINDS.find((known) => known === view.kind) ?? 'other'
  return {
    path: view.path,
    name: view.name,
    size: view.size,
    kind,
    ...(view.token === undefined || view.token === '' ? {} : { token: view.token }),
  }
}

/** Opens a file of the allowed folders in its default application. */
export async function openFile(path: string): Promise<void> {
  await FilesService.Open(path)
}

/** Shows a file of the allowed folders in the system's file manager. */
export async function showFileInFolder(path: string): Promise<void> {
  await FilesService.ShowInFolder(path)
}

/**
 * Reads a text file of the allowed folders for the side panel: a direct
 * action of the user, nothing is sent to the model. A refusal rejects with
 * an error code (files.outside_folders, files.not_text…).
 */
export async function previewFile(path: string): Promise<FilePreview> {
  return FilesService.Preview(path)
}

/**
 * Opens a link of a previewed Markdown file in the system browser, never in
 * the app. Only web and mail addresses: a relative link of a local file
 * points to nothing the browser can open.
 */
export function openExternal(url: string): void {
  if (/^(https?:|mailto:)/i.test(url)) {
    void Browser.OpenURL(url)
  }
}
