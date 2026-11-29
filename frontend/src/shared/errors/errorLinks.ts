import { createContext, useContext } from 'react'

/**
 * Where an error message may send the user. The app provides the
 * callbacks (shared imports neither the features nor the app); without
 * them, a message shows no link.
 */
export interface ErrorLinks {
  /** Opens a section of the settings ("toolkit"). */
  openSettings?: (section: string) => void
  /** Opens a page of the user guide ("page#section"). */
  openGuide?: (target: string) => void
}

const ErrorLinksContext = createContext<ErrorLinks>({})

/** Gives the error messages below it their links. */
export const ErrorLinksProvider = ErrorLinksContext.Provider

export function useErrorLinks(): ErrorLinks {
  return useContext(ErrorLinksContext)
}

/** The links of an error code: a settings section, a guide page, or both. */
export interface CodeLinks {
  settings?: { section: string; label: 'errorLinks.toolkitSettings' }
  guide?: { target: string; label: 'errorLinks.toolkitGuide' }
}

/**
 * The codes whose message offers links. An outdated toolkit (E45-6, E45-7)
 * points to its settings section and to the guide's update instructions.
 */
export const CODE_LINKS: Readonly<Record<string, CodeLinks>> = {
  'settings.toolkit_outdated': {
    settings: { section: 'toolkit', label: 'errorLinks.toolkitSettings' },
    guide: { target: 'toolkit#update-the-toolkit', label: 'errorLinks.toolkitGuide' },
  },
}
