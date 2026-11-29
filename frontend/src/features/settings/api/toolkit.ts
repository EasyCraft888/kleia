import type {
  ToolkitChoiceView,
  ToolkitHealthView,
  ToolkitView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as ToolkitService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/toolkitservice'

export type { ToolkitChoiceView, ToolkitHealthView, ToolkitView }

// A refusal rejects with an error code (settings.invalid_url,
// settings.consent_required, settings.insecure_transport…).

/** The Kleia toolkit section: the saved address, the trust, the capabilities using it. */
export async function getToolkit(): Promise<ToolkitView> {
  return ToolkitService.View()
}

/**
 * The saved toolkit's state: unreachable, outdated (with its version and the API revision needed),
 * unauthorized (key refused) or ready; bounded to a few seconds.
 */
export async function toolkitHealth(): Promise<ToolkitHealthView> {
  return ToolkitService.Health()
}

/**
 * Saves the toolkit's address, trust and key; `consent` is the user's, for an address off this
 * computer. `apiKey` is written to the keychain, never read back; `clearKey` deletes the saved one.
 */
export async function setToolkit(choice: ToolkitChoiceView): Promise<void> {
  return ToolkitService.Set(choice)
}
