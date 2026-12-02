import type { DocumentsView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as DocumentsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/documentsservice'

export type { DocumentsView }

// A refusal rejects with an error code (settings.unknown_provider…).

/** The Documents section: who reads documents, and what the Kleia toolkit reads. */
export async function getDocuments(): Promise<DocumentsView> {
  return DocumentsService.View()
}

/**
 * Saves who reads documents: the Kleia toolkit, or '' for no one. It
 * records no consent (consentToToolkit does).
 */
export async function setDocumentProvider(id: string): Promise<void> {
  return DocumentsService.SetProvider(id)
}

/**
 * Records the user's consent to send documents to the Kleia toolkit off
 * this computer: called only when the user confirms "Documents leave this
 * computer".
 */
export async function consentToToolkit(): Promise<void> {
  return DocumentsService.Consent()
}
