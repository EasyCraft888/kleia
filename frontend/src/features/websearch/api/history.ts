import * as WebSearchService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/websearchservice'

/** A past web search (wails.WebSearchEntry). */
export interface WebSearchEntry {
  conversationId: string
  conversationTitle: string
  callId: string
  query: string
  /** When the results came back; undefined when unknown. */
  at: Date | undefined
  /** The view data of the results, unvalidated (see parseWebSearchResults). */
  data: unknown
}

/** The content of the "Web search" side panel (wails.WebSearchHistory). */
export interface WebSearchHistoryData {
  /** Whether the web search module is on. */
  enabled: boolean
  /** The most recent searches, newest first. */
  entries: WebSearchEntry[]
}

/** The most recent successful web searches across the conversations. */
export async function loadWebSearchHistory(): Promise<WebSearchHistoryData> {
  const history = await WebSearchService.History()
  return {
    enabled: history.enabled,
    entries: (history.entries ?? []).map((e) => ({
      conversationId: e.conversationId,
      conversationTitle: e.conversationTitle,
      callId: e.callId,
      query: e.query,
      at: e.at === undefined || e.at === '' ? undefined : new Date(e.at),
      data: e.data as unknown,
    })),
  }
}
