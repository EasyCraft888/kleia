import { useEffect, useMemo, useRef, useState, type RefObject } from 'react'

const ALL = 'md-find'
const CURRENT = 'md-find-current'

/** Every occurrence of `query` in the text of `root`, case- and accent-insensitive. */
export function findRanges(root: Node, query: string): Range[] {
  const needle = fold(query)
  if (needle === '') {
    return []
  }
  const ranges: Range[] = []
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
    const text = node.textContent ?? ''
    const haystack = fold(text)
    // Folding keeps one character per character, so offsets still match.
    if (haystack.length !== text.length) {
      continue
    }
    for (let at = haystack.indexOf(needle); at >= 0; at = haystack.indexOf(needle, at + needle.length)) {
      const range = document.createRange()
      range.setStart(node, at)
      range.setEnd(node, at + needle.length)
      ranges.push(range)
    }
  }
  return ranges
}

function fold(text: string): string {
  return text
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .normalize('NFC')
    .toLowerCase()
}

/** The CSS Custom Highlight API, when the engine has it (WebKit 17.2+). */
function highlights(): HighlightRegistry | undefined {
  return typeof CSS !== 'undefined' && 'highlights' in CSS ? CSS.highlights : undefined
}

export interface FindState {
  total: number
  /** Index of the current match; -1 when there is none. */
  current: number
  next: () => void
  previous: () => void
}

/**
 * Runs `scan` on the rendered element after mount, whenever `deps` change,
 * and whenever its content changes (late highlighting, math, diagrams).
 */
export function useDomScan(
  root: RefObject<HTMLElement | null>,
  scan: (element: HTMLElement) => void,
  deps: readonly unknown[],
): void {
  useEffect(() => {
    const element = root.current
    if (element === null) {
      return
    }
    const run = () => {
      scan(element)
    }
    const frame = requestAnimationFrame(run)
    const observer = new MutationObserver(run)
    observer.observe(element, { childList: true, subtree: true, characterData: true })
    return () => {
      cancelAnimationFrame(frame)
      observer.disconnect()
    }
    // `scan` is a fresh closure on each render: `deps` says when it changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [root, ...deps])
}

/**
 * Find in a rendered document: highlights every match without touching the
 * DOM (CSS Custom Highlight API), marks the current one and scrolls it into
 * view.
 */
export function useFind(root: RefObject<HTMLElement | null>, query: string): FindState {
  const [ranges, setRanges] = useState<Range[]>([])
  const [current, setCurrent] = useState(0)
  const scanned = useRef<string | undefined>(undefined)

  // A new query starts at its first match; a rescan of the same query (the
  // content changed) keeps the position when it still exists.
  useDomScan(
    root,
    (element) => {
      const found = findRanges(element, query)
      const fresh = scanned.current !== query
      scanned.current = query
      setRanges(found)
      setCurrent((c) => (fresh || c >= found.length ? 0 : c))
    },
    [query],
  )

  useEffect(() => {
    const registry = highlights()
    const range = ranges[current]
    if (registry !== undefined && ranges.length > 0) {
      registry.set(ALL, new Highlight(...ranges))
      if (range !== undefined) {
        registry.set(CURRENT, new Highlight(range))
      }
    }
    range?.startContainer.parentElement?.scrollIntoView({ block: 'center' })
    return () => {
      registry?.delete(ALL)
      registry?.delete(CURRENT)
    }
  }, [ranges, current])

  return useMemo(() => {
    const total = ranges.length
    return {
      total,
      current: total === 0 ? -1 : current,
      next: () => {
        setCurrent((c) => (total === 0 ? 0 : (c + 1) % total))
      },
      previous: () => {
        setCurrent((c) => (total === 0 ? 0 : (c - 1 + total) % total))
      },
    }
  }, [ranges, current])
}
