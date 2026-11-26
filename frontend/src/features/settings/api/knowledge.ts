import { Events } from '@wailsio/runtime'
import { State, type Progress } from '@/bindings/github.com/easycraft/kleia/internal/modules/knowledge/models'
import type {
  KnowledgeEmbedderTestView,
  KnowledgeEmbedderView,
  KnowledgeModelView,
  KnowledgeProviderView,
  KnowledgeSourceView,
  KnowledgeView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as KnowledgeService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice'

export { State as IndexerState }
export type {
  KnowledgeEmbedderTestView,
  KnowledgeEmbedderView,
  KnowledgeModelView,
  KnowledgeProviderView,
  KnowledgeSourceView,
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

export async function addSources(paths: string[]): Promise<void> {
  return KnowledgeService.AddSources(paths)
}

export async function removeSource(path: string): Promise<void> {
  return KnowledgeService.RemoveSource(path)
}

/** Chooses the embedder; an empty provider is the local one. */
export async function setEmbedder(embedder: KnowledgeEmbedderView): Promise<void> {
  return KnowledgeService.SetEmbedder(embedder)
}

/** Sends one probe text to the provider's model: the size of its vectors. Saves nothing. */
export async function testEmbedder(embedder: KnowledgeEmbedderView): Promise<KnowledgeEmbedderTestView> {
  return KnowledgeService.TestEmbedder(embedder)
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
