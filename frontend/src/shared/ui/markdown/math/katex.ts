import { useEffect, useSyncExternalStore } from 'react'
import type { Options } from 'react-markdown'

type PluggableList = NonNullable<Options['rehypePlugins']>

/**
 * KaTeX settings (ADR 0046): no `\href`, `\url`, `\includegraphics` or HTML
 * extension (`trust: false`), bounded macro expansion and sizes, and an
 * error shown as the red source rather than thrown.
 */
const OPTIONS = {
  throwOnError: false,
  strict: 'ignore',
  trust: false,
  maxExpand: 1000,
  maxSize: 40,
  output: 'htmlAndMathml',
} as const

let plugins: PluggableList | undefined
let loading: Promise<void> | undefined
const listeners = new Set<() => void>()

/** Loads rehype-katex and its stylesheet and fonts, bundled with the app, once. */
export function loadKatex(): Promise<void> {
  loading ??= Promise.all([import('rehype-katex'), import('katex/dist/katex.min.css')]).then(([{ default: katex }]) => {
    plugins = [[katex, OPTIONS]]
    listeners.forEach((l) => {
      l()
    })
  })
  return loading
}

function snapshot(): PluggableList | undefined {
  return plugins
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** Whether a text holds `$$` math (single dollars are never math). */
export function hasMath(source: string): boolean {
  return source.includes('$$')
}

/**
 * The KaTeX rehype plugins once loaded. A text with math starts the load:
 * until it ends the formulas show as their source, then the reader renders
 * again.
 */
export function useKatexPlugins(needed: boolean): PluggableList | undefined {
  const current = useSyncExternalStore(subscribe, snapshot, snapshot)
  useEffect(() => {
    if (needed) {
      void loadKatex()
    }
  }, [needed])
  return needed ? current : undefined
}
