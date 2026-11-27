import type { ReactNode } from 'react'
import { CalendarSettings } from '@/features/calendar'
import { ContactsSettings } from '@/features/contacts'
import { MemoryList } from '@/features/memory'

/** What a module adds below its generated settings form, keyed by module id. */
const EXTRAS: Record<string, () => ReactNode> = {
  memory: () => <MemoryList />,
  calendar: () => <CalendarSettings />,
  contacts: () => <ContactsSettings />,
}

/** The extra content of a module's settings page, or null. */
export function renderModuleExtra(moduleId: string): ReactNode {
  return EXTRAS[moduleId]?.() ?? null
}
