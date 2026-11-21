import { Events } from '@wailsio/runtime'
import type {
  ConversationUsage,
  ModelEntry,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as ModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice'

export type { ConversationUsage, ModelEntry }

export async function listModels(): Promise<ModelEntry[]> {
  return (await ModelService.List()) ?? []
}

export async function selection(conversationId: string | undefined): Promise<ModelEntry | null> {
  return ModelService.Selection(conversationId ?? '')
}

export async function setModel(conversationId: string, model: ModelEntry): Promise<void> {
  await ModelService.SetModel(conversationId, model.provider, model.model)
}

export async function usage(conversationId: string): Promise<ConversationUsage> {
  return ModelService.Usage(conversationId)
}

/** Calls `listener` when the usage or the model of a conversation may have changed. */
export function onUsageChanged(listener: () => void): () => void {
  const offList = Events.On('conversations:changed', listener)
  const offAgent = Events.On('agent:event', (event) => {
    if (event.data.kind === 'finished') {
      listener()
    }
  })
  return () => {
    offList()
    offAgent()
  }
}
