import { useSyncExternalStore } from 'react'

function subscribe(onChange: () => void): () => void {
  const observer = new MutationObserver(onChange)
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
  return () => {
    observer.disconnect()
  }
}

function snapshot(): boolean {
  return document.documentElement.classList.contains('dark')
}

/** Whether the dark theme is applied (the `dark` class of the document), live. */
export function useIsDark(): boolean {
  return useSyncExternalStore(subscribe, snapshot, () => false)
}
