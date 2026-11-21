import { Events } from '@wailsio/runtime'
import type {
  CostBudget,
  CostConversation,
  CostDay,
  CostModel,
  CostProvider,
  CostSummary,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as CostService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/costservice'

export type { CostBudget, CostConversation, CostDay, CostModel, CostProvider, CostSummary }

/** The costs of a month written YYYY-MM ("": the backend's current month). */
export async function summary(month: string): Promise<CostSummary> {
  return CostService.Summary(month)
}

/**
 * Calls `listener` when the costs may have changed: the backend signals a
 * conversation change once the conversation and its usage are saved.
 */
export function onCostsChanged(listener: () => void): () => void {
  return Events.On('conversations:changed', listener)
}
