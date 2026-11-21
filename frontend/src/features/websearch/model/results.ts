/** A web search result, as websearch.search gives it to its view (ADR 0011). */
export interface WebSearchResult {
  title: string
  url: string
  snippet: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isResult(value: unknown): value is WebSearchResult {
  return (
    isRecord(value) &&
    typeof value['title'] === 'string' &&
    typeof value['url'] === 'string' &&
    typeof value['snippet'] === 'string'
  )
}

/**
 * Validates the `data` of a websearch.search call: `{"results":[{title, url,
 * snippet}]}`. Anything else (missing, older call, unexpected shape) is null,
 * so the tool block falls back to its text.
 */
export function parseWebSearchResults(data: unknown): WebSearchResult[] | null {
  if (!isRecord(data) || !Array.isArray(data['results'])) {
    return null
  }
  const results: unknown[] = data['results']
  if (!results.every(isResult)) {
    return null
  }
  return results.map(({ title, url, snippet }) => ({ title, url, snippet }))
}

/** The link as a URL if it is a web link (http or https, with a host); null otherwise. */
export function safeHttpUrl(link: string): URL | null {
  // Same rule as the backend (websearch.isWebLink): an absolute http(s) URL
  // with a host, so "http:example.org" or "https:///path" are refused.
  if (!/^https?:\/\/[^/?#]/i.test(link)) {
    return null
  }
  let url: URL
  try {
    url = new URL(link)
  } catch {
    return null
  }
  return (url.protocol === 'http:' || url.protocol === 'https:') && url.hostname !== '' ? url : null
}
