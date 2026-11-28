import * as ModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice'
import * as ProjectService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice'

/** A model offered in the settings (wails.ModelEntry). */
export interface OfferedModel {
  provider: string
  model: string
}

/** The models offered in the settings, in their order. */
export async function offeredModels(): Promise<OfferedModel[]> {
  return ((await ModelService.List()) ?? []).map((m) => ({ provider: m.provider, model: m.model }))
}

/** Replaces the instructions added to the prompt of the project's conversations (E30-6). */
export async function setProjectInstructions(id: string, text: string): Promise<void> {
  await ProjectService.SetInstructions(id, text)
}

/**
 * Names the model the project's new conversations start on, both "" for the
 * default one; rejects with model.not_configured for a model not offered.
 */
export async function setProjectModel(id: string, provider: string, model: string): Promise<void> {
  await ProjectService.SetModel(id, provider, model)
}
