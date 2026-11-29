import { useCallback, useState } from 'react'

const KEY = 'kleia.chat.showDetails'

/**
 * Whether the thread shows the agent's steps (tool blocks, waits, usage) or
 * only its answers. Display only: the agent runs the same either way.
 * Remembered by this window; an unreadable storage shows the details.
 */
export function loadShowDetails(): boolean {
  try {
    return window.localStorage.getItem(KEY) !== 'false'
  } catch {
    return true
  }
}

/** Remembers the choice; a storage that refuses is ignored. */
export function saveShowDetails(show: boolean): void {
  try {
    window.localStorage.setItem(KEY, String(show))
  } catch {
    // Nothing to do: the details show again next time.
  }
}

/** The remembered choice and its setter. */
export function useShowDetails(): [boolean, (show: boolean) => void] {
  const [show, setShow] = useState(loadShowDetails)
  const update = useCallback((next: boolean) => {
    saveShowDetails(next)
    setShow(next)
  }, [])
  return [show, update]
}
