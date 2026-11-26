import { Events } from '@wailsio/runtime'
import { State, type Progress } from '@/bindings/github.com/easycraft/kleia/internal/modules/knowledge/models'
import type {
  KnowledgeEmbedderTestView,
  KnowledgeEmbedderView,
  KnowledgeModelView,
  KnowledgeProviderView,
  KnowledgeScopeView,
  KnowledgeSourceView,
  KnowledgeStoreStateView,
  KnowledgeStoreView,
  KnowledgeView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as KnowledgeService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice'

export { State as IndexerState }
export type {
  KnowledgeEmbedderTestView,
  KnowledgeEmbedderView,
  KnowledgeModelView,
  KnowledgeProviderView,
  KnowledgeScopeView,
  KnowledgeSourceView,
  KnowledgeStoreStateView,
  KnowledgeStoreView,
  KnowledgeView,
  Progress,
}

/** Download of the local model, in bytes. */
export interface ModelDownload {
  done: number
  total: number
}

// A refusal rejects with an error code (knowledge.invalid_source,
// knowledge.invalid_embedder, knowledge.embedder_dimensions_mismatch,
// settings.unknown_provider…).

/** The semantic search section: sources, embedder, progress, model. */
export async function getKnowledge(): Promise<KnowledgeView> {
  return KnowledgeService.Get()
}

/** Opens the native picker; the files and folders picked, none if cancelled. */
export async function chooseSources(): Promise<string[]> {
  return (await KnowledgeService.Choose()) ?? []
}

// Scopes (ADR 0064): every change is saved and starts an indexing pass. A
// refusal rejects with its code (knowledge.default_scope_locked,
// knowledge.invalid_scope_name, knowledge.scope_not_found…).

/** Creates an empty scope named `name`. */
export async function createScope(name: string): Promise<KnowledgeScopeView> {
  return KnowledgeService.CreateScope(name)
}

export async function renameScope(id: string, name: string): Promise<void> {
  return KnowledgeService.RenameScope(id, name)
}

/** Deletes a scope; never the default one. */
export async function deleteScope(id: string): Promise<void> {
  return KnowledgeService.DeleteScope(id)
}

/** Adds files or folders to a scope. */
export async function addScopeSources(id: string, paths: string[]): Promise<void> {
  return KnowledgeService.AddScopeSources(id, paths)
}

export async function removeScopeSource(id: string, path: string): Promise<void> {
  return KnowledgeService.RemoveScopeSource(id, path)
}

/** Leaves files or folders inside a folder source of a scope out of it. */
export async function excludePaths(id: string, source: string, paths: string[]): Promise<void> {
  return KnowledgeService.ExcludePaths(id, source, paths)
}

/** Takes back into a source a path it excluded. */
export async function includePath(id: string, source: string, path: string): Promise<void> {
  return KnowledgeService.IncludePath(id, source, path)
}

/** Chooses the embedder; an empty provider is the local one. */
export async function setEmbedder(embedder: KnowledgeEmbedderView): Promise<void> {
  return KnowledgeService.SetEmbedder(embedder)
}

/** Sends one probe text to the provider's model: the size of its vectors. Saves nothing. */
export async function testEmbedder(embedder: KnowledgeEmbedderView): Promise<KnowledgeEmbedderTestView> {
  return KnowledgeService.TestEmbedder(embedder)
}

/** Chooses the vector store; kind "" is the local index. Starts a full pass. */
export async function setStore(store: KnowledgeStoreView): Promise<void> {
  return KnowledgeService.SetStore(store)
}

/** Writes the vector store's key to the keychain. */
export async function setStoreKey(key: string): Promise<void> {
  return KnowledgeService.SetStoreKey(key)
}

/** Tests the store of the form, reading only; the typed key, if any, is used. Saves nothing. */
export async function testStore(store: KnowledgeStoreView): Promise<void> {
  return KnowledgeService.TestStore(store)
}

/** Calls `listener` with every progress of the indexer. */
export function onKnowledgeProgress(listener: (p: Progress) => void): () => void {
  return Events.On('knowledge:progress', (event) => {
    listener(event.data as Progress)
  })
}

/** Calls `listener` as the local model downloads. */
export function onModelDownload(listener: (d: ModelDownload) => void): () => void {
  return Events.On('knowledge:model', (event) => {
    listener(event.data as ModelDownload)
  })
}
