import type { ReactNode } from 'react'
import { WebSearchHistory } from '@/features/websearch'
import type { ModuleId } from './shell/Sidebar'

/** What a module's side panel can ask the application. */
export interface ModulePanelActions {
  /** Opens a conversation in the centre; the panel stays open. */
  onOpenConversation: (id: string) => void
  /** Opens the settings. */
  onOpenSettings: () => void
}

/**
 * The side panel of each module that has one, keyed by sidebar id. The
 * sidebar's "web" is the "websearch" module.
 */
export const MODULE_PANELS: Partial<Record<ModuleId, (actions: ModulePanelActions) => ReactNode>> = {
  web: (actions) => <WebSearchHistory {...actions} />,
}
