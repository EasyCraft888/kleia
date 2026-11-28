import type { ReactNode } from 'react'
import { AgendaPanel } from '@/features/calendar'
import { ContactsPanel } from '@/features/contacts'
import { InboxPanel } from '@/features/email'
import { WebSearchHistory } from '@/features/websearch'
import type { ModuleId } from './shell/Sidebar'

/** What a module's side panel can ask the application. */
export interface ModulePanelActions {
  /** Opens a conversation in the centre; the panel stays open. */
  onOpenConversation: (id: string) => void
  /** Opens the settings. */
  onOpenSettings: () => void
  /** Opens the settings on the page of this module. */
  onOpenModuleSettings: (moduleId: string) => void
}

/**
 * The side panel of each module that has one, keyed by sidebar id. The
 * sidebar's "web" is the "websearch" module.
 */
export const MODULE_PANELS: Partial<Record<ModuleId, (actions: ModulePanelActions) => ReactNode>> = {
  web: (actions) => (
    <WebSearchHistory onOpenConversation={actions.onOpenConversation} onOpenSettings={actions.onOpenSettings} />
  ),
  emails: (actions) => (
    <InboxPanel
      onOpenSettings={() => {
        actions.onOpenModuleSettings('email')
      }}
    />
  ),
  calendar: (actions) => (
    <AgendaPanel
      onOpenSettings={() => {
        actions.onOpenModuleSettings('calendar')
      }}
    />
  ),
  contacts: (actions) => (
    <ContactsPanel
      onOpenSettings={() => {
        actions.onOpenModuleSettings('contacts')
      }}
    />
  ),
}
