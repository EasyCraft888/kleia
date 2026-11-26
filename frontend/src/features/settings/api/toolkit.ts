import type {
  ToolkitChoiceView,
  ToolkitHealthView,
  ToolkitView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as ToolkitService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/toolkitservice'

export type { ToolkitChoiceView, ToolkitHealthView, ToolkitView }

// A refusal rejects with an error code (settings.invalid_url,
// settings.consent_required…).

/** The Kleia toolkit section: the saved address, the trust, the capabilities using it. */
export async function getToolkit(): Promise<ToolkitView> {
  return ToolkitService.View()
}

/** Whether the saved toolkit answers its health route; bounded to a few seconds. */
export async function toolkitHealth(): Promise<ToolkitHealthView> {
  return ToolkitService.Health()
}

/** Saves the toolkit's address and trust; `consent` is the user's, for an address off this computer. */
export async function setToolkit(choice: ToolkitChoiceView): Promise<void> {
  return ToolkitService.Set(choice)
}
