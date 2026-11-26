/** The tabs of the conversation panel, in their order. */
export const TABS = ['files', 'sources', 'permissions', 'settings'] as const

export type Tab = (typeof TABS)[number]

const KEY = 'kleia.conversationPanel.tab'

function isTab(value: unknown): value is Tab {
  return typeof value === 'string' && (TABS as readonly string[]).includes(value)
}

/**
 * The tab last used, remembered by this window across openings of the
 * panel (a convenience: unreadable storage opens the first tab).
 */
export function loadLastTab(): Tab {
  try {
    const saved = window.localStorage.getItem(KEY)
    return isTab(saved) ? saved : 'files'
  } catch {
    return 'files'
  }
}

/** Remembers the tab used; a storage that refuses is ignored. */
export function saveLastTab(tab: string): Tab | undefined {
  if (!isTab(tab)) {
    return undefined
  }
  try {
    window.localStorage.setItem(KEY, tab)
  } catch {
    // Nothing to do: the panel opens on the first tab next time.
  }
  return tab
}
