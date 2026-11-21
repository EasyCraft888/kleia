import { useEffect } from 'react'

const DARK = '(prefers-color-scheme: dark)'

/** Applies the system theme (light or dark) to the document, live. */
export function useSystemTheme(): void {
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') {
      return
    }
    const query = window.matchMedia(DARK)
    const apply = () => {
      document.documentElement.classList.toggle('dark', query.matches)
    }
    apply()
    query.addEventListener('change', apply)
    return () => {
      query.removeEventListener('change', apply)
    }
  }, [])
}
