import {
  DocumentModuleState,
  type DocumentModuleView,
  type DocumentTypeView,
  type DocumentsView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as DocumentsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/documentsservice'

export { DocumentModuleState }
export type { DocumentModuleView, DocumentTypeView, DocumentsView }

/** The routing table: each document type and the ids of its modules, in order. */
export type DocumentRoutes = Record<string, string[]>

// A refusal rejects with an error code (settings.invalid,
// settings.unknown_module…).

/** The Documents section: every type with its modules, and every module. */
export async function getDocuments(): Promise<DocumentsView> {
  return DocumentsService.View()
}

/** Saves the whole table; it records no consent (consentToModule does). */
export async function setDocumentRoutes(routes: DocumentRoutes): Promise<void> {
  return DocumentsService.SetRoutes(routes)
}

/** Restores the default table; the consents are kept. */
export async function resetDocumentRoutes(): Promise<void> {
  return DocumentsService.Reset()
}

/**
 * Records the user's consent to send documents to a remote module: called
 * only when the user confirms "Documents leave this computer".
 */
export async function consentToModule(id: string): Promise<void> {
  return DocumentsService.Consent(id)
}
