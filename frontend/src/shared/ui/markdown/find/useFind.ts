import { useEffect, useId, useMemo, useRef, useState, type RefObject } from 'react'
import { CHROME } from '../copy'

const ALL = 'md-find'
const CURRENT = 'md-find-current'

/** Every occurrence of `query` in the text of `root`, case- and accent-insensitive. */
export function findRanges(root: Node, query: string): Range[] {
  const needle = fold(query)
  if (needle === '') {
    return []
  }
  const ranges: Range[] = []
  // The reader's own controls (Copy, the language…) are not the text.
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: (node) =>
      node.parentElement?.closest(`[${CHROME}]`) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
  })
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
    const text = node.textContent ?? ''
    const { folded, offsets } = foldWithOffsets(text)
    for (let at = folded.indexOf(needle); at >= 0; at = folded.indexOf(needle, at + needle.length)) {
      const range = document.createRange()
      range.setStart(node, offsets[at] ?? 0)
      range.setEnd(node, offsets[at + needle.length] ?? text.length)
      ranges.push(range)
    }
  }
  return ranges
}

function fold(text: string): string {
  return text
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
}

/**
 * The folded text and, for each of its characters (plus the end), the
 * offset in `text` it comes from: folding drops accents, decomposed (NFD,
 * as macOS file names write them) or not, so lengths differ.
 */
function foldWithOffsets(text: string): { folded: string; offsets: number[] } {
  // The common case, ASCII: one character per character.
  // eslint-disable-next-line no-control-regex
  if (/^[\x00-\x7f]*$/.test(text)) {
    return { folded: text.toLowerCase(), offsets: Array.from({ length: text.length + 1 }, (_, i) => i) }
  }
  let folded = ''
  const offsets: number[] = []
  let at = 0
  for (const char of text) {
    const part = fold(char)
    offsets.push(...Array.from(part, () => at))
    folded += part
    at += char.length
  }
  offsets.push(at)
  return { folded, offsets }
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
 * The matches of every open document, by document: the highlight names are
 * global, so each document's matches join the others' instead of replacing
 * them.
 */
const NONE: Range[] = []

const marked = new Map<string, { all: Range[]; current: Range | undefined }>()

function paint(): void {
  const registry = highlights()
  if (registry === undefined) {
    return
  }
  const all = [...marked.values()].flatMap((m) => m.all)
  const current = [...marked.values()].flatMap((m) => (m.current === undefined ? [] : [m.current]))
  if (all.length === 0) {
    registry.delete(ALL)
  } else {
    registry.set(ALL, new Highlight(...all))
  }
  if (current.length === 0) {
    registry.delete(CURRENT)
  } else {
    registry.set(CURRENT, new Highlight(...current))
  }
}

function sameRanges(a: readonly Range[], b: readonly Range[]): boolean {
  return (
    a.length === b.length &&
    a.every((r, i) => {
      const o = b[i]
      return (
        r.startContainer === o?.startContainer &&
        r.startOffset === o.startOffset &&
        r.endContainer === o.endContainer &&
        r.endOffset === o.endOffset
      )
    })
  )
}

/**
 * Find in a rendered document: highlights every match without touching the
 * DOM (CSS Custom Highlight API), marks the current one and scrolls it into
 * view when the user moves to it, never because the content changed.
 */
export function useFind(root: RefObject<HTMLElement | null>, query: string): FindState {
  const id = useId()
  const [found, setFound] = useState<{ query: string; ranges: Range[] }>({ query: '', ranges: [] })
  const [current, setCurrent] = useState(0)
  const scanned = useRef<string | undefined>(undefined)
  const shown = useRef<{ query: string; current: number } | undefined>(undefined)

  // A new query starts at its first match; a rescan of the same query (the
  // content changed) keeps the position when it still exists.
  useDomScan(
    root,
    (element) => {
      const ranges = findRanges(element, query)
      const fresh = scanned.current !== query
      scanned.current = query
      setFound((prev) => (prev.query === query && sameRanges(prev.ranges, ranges) ? prev : { query, ranges }))
      setCurrent((c) => (fresh || c >= ranges.length ? 0 : c))
    },
    [query],
  )

  // Until the scan of a new query lands, the matches are the old query's.
  const ranges = found.query === query ? found.ranges : NONE

  useEffect(() => {
    const range = ranges[current]
    marked.set(id, { all: ranges, current: range })
    paint()
    const moved = shown.current?.query !== query || shown.current.current !== current
    if (range !== undefined && moved) {
      shown.current = { query, current }
      range.startContainer.parentElement?.scrollIntoView({ block: 'center' })
    }
    return () => {
      marked.delete(id)
      paint()
    }
  }, [id, ranges, current, query])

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
