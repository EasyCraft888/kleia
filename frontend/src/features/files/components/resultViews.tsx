import type { ReactNode } from 'react'
import { parseContent, parseMatches } from '../model/data'
import { FileContentView } from './FileContentView'
import { SearchResults } from './SearchResults'

export interface FileResultCallbacks {
  /** Opens the preview of a file in the side panel. */
  onOpen: (path: string) => void
}

/**
 * Views of the files tools' results, by tool name, for the tool blocks of
 * the chat. A view returns null when the data is not what it expects: the
 * block then shows the text result.
 */
export function fileResultViews({ onOpen }: FileResultCallbacks): Record<string, (data: unknown) => ReactNode> {
  return {
    'files.search': (data) => {
      const matches = parseMatches(data)
      return matches === undefined ? null : <SearchResults matches={matches} onOpen={onOpen} />
    },
    'files.read': (data) => {
      const file = parseContent(data)
      return file === undefined ? null : <FileContentView file={file} compact />
    },
  }
}
