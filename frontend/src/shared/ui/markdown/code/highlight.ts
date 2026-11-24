import type { HighlighterCore } from 'shiki/core'

/** A highlighted piece of a line: its text and its colour in each theme. */
export interface Token {
  content: string
  light?: string | undefined
  dark?: string | undefined
}

/** Above this size a block stays plain text: highlighting would stall the UI. */
const MAX_CHARS = 60_000
/** Highlighted blocks kept, so a remounted block does not highlight again. */
const CACHE_SIZE = 200

/** Short names models use that Shiki knows under another one. */
const ALIASES: Record<string, string> = {
  golang: 'go',
  shell: 'sh',
  console: 'shellsession',
  terminal: 'shellsession',
  plaintext: 'text',
  txt: 'text',
  patch: 'diff',
}

let highlighter: Promise<HighlighterCore> | undefined
const cache = new Map<string, Token[][]>()

/**
 * Shiki, its JavaScript regex engine (no WebAssembly) and its two themes,
 * loaded on the first code block. Every grammar is a lazy chunk of the
 * bundle: none is fetched from the network (ADR 0046).
 */
function load(): Promise<HighlighterCore> {
  highlighter ??= Promise.all([import('shiki/core'), import('shiki/engine/javascript'), import('shiki/themes')]).then(
    ([{ createHighlighterCore }, { createJavaScriptRegexEngine }, { bundledThemes }]) =>
      createHighlighterCore({
        themes: [bundledThemes['github-light'](), bundledThemes['github-dark']()],
        langs: [],
        engine: createJavaScriptRegexEngine({ forgiving: true }),
      }),
  )
  return highlighter
}

/** The grammar name for a fence's info string, or undefined when unknown. */
export async function resolveLanguage(language: string): Promise<string | undefined> {
  const name = language.toLowerCase()
  const id = ALIASES[name] ?? name
  if (id === 'text' || id === '') {
    return undefined
  }
  const { bundledLanguages } = await import('shiki/langs')
  return id in bundledLanguages ? id : undefined
}

/** The highlighted lines already computed for `code`, read synchronously. */
export function highlighted(code: string, language: string): Token[][] | undefined {
  return cache.get(`${language}\0${code}`)
}

/**
 * Highlights `code` in `language`, or resolves undefined when the language
 * is unknown or the block too large: the caller keeps the plain text.
 */
export async function highlight(code: string, language: string): Promise<Token[][] | undefined> {
  const key = `${language}\0${code}`
  const cached = cache.get(key)
  if (cached !== undefined) {
    return cached
  }
  if (code.length > MAX_CHARS) {
    return undefined
  }
  const id = await resolveLanguage(language)
  if (id === undefined) {
    return undefined
  }
  const [shiki, { bundledLanguages }] = await Promise.all([load(), import('shiki/langs')])
  if (!shiki.getLoadedLanguages().includes(id)) {
    const grammar = bundledLanguages[id as keyof typeof bundledLanguages]
    await shiki.loadLanguage(grammar())
  }
  const { tokens } = shiki.codeToTokens(code, { lang: id, themes: { light: 'github-light', dark: 'github-dark' } })
  const lines = tokens.map((line) =>
    line.map(({ content, htmlStyle }) => ({ content, light: htmlStyle?.['color'], dark: htmlStyle?.['--shiki-dark'] })),
  )
  if (cache.size >= CACHE_SIZE) {
    const oldest = cache.keys().next().value
    if (oldest !== undefined) {
      cache.delete(oldest)
    }
  }
  cache.set(key, lines)
  return lines
}
