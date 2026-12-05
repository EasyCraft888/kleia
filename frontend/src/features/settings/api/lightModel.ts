import type {
  LightModelChoiceView,
  LightModelSwitchesView,
  LightModelSwitchView,
  LightModelView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as LightModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lightmodelservice'

export type { LightModelChoiceView, LightModelSwitchesView, LightModelSwitchView, LightModelView }

/** A micro-feature of the light model, by the name of its switch in the settings (ADR 0098). */
export type LightModelFeature = 'suggestions' | 'titles' | 'command_summaries'

// A refusal rejects with an error code (settings.unknown_provider,
// settings.invalid with the field in error…).

/** The light model section: the choice, the model in force, the switches. */
export async function getLightModel(): Promise<LightModelView> {
  return LightModelService.View()
}

/** Chooses the light model; an empty provider clears the choice: it then follows the situation. */
export async function setLightModelChoice(choice: LightModelChoiceView): Promise<void> {
  return LightModelService.SetChoice(choice)
}

/** Turns a micro-feature on or off; a value equal to the situation's default is not written. */
export async function setLightModelSwitch(feature: LightModelFeature, on: boolean): Promise<void> {
  return LightModelService.SetSwitch(feature, on)
}
