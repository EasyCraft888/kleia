import type { SetupView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as SetupService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/setupservice'

export type { SetupView }

/** Whether the setup wizard opens at startup, and what the setup lacks. */
export async function getSetupStatus(): Promise<SetupView> {
  return SetupService.Status()
}

/** Records that the user went through the wizard: it no longer opens on its own. */
export async function completeSetup(): Promise<void> {
  return SetupService.Complete()
}
