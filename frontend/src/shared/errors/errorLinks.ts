import { createContext, useContext } from 'react'

/**
 * Where an error message may send the user. The app provides the
 * callbacks (shared imports neither the features nor the app); without
 * them, a message shows no link.
 */
export interface ErrorLinks {
  /** Opens a section of the settings ("toolkit", "providers"). */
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
  settings?: { section: string; label: 'errorLinks.toolkitSettings' | 'errorLinks.providerSettings' }
  guide?: { target: string; label: 'errorLinks.toolkitGuide' }
}

/** The link to the settings of the model providers. */
const PROVIDER_SETTINGS: CodeLinks = {
  settings: { section: 'providers', label: 'errorLinks.providerSettings' },
}

/**
 * The codes whose message offers links. An outdated toolkit (E45-6, E45-7)
 * points to its settings section and to the guide's update instructions; a
 * refused key or an unknown model (F1-2), no model configured (F1-5), and a
 * model that cannot use tools (F1-8, a notice), to the providers' settings.
 */
export const CODE_LINKS: Readonly<Record<string, CodeLinks>> = {
  'settings.toolkit_outdated': {
    settings: { section: 'toolkit', label: 'errorLinks.toolkitSettings' },
    guide: { target: 'toolkit#update-the-toolkit', label: 'errorLinks.toolkitGuide' },
  },
  'model.unauthorized': PROVIDER_SETTINGS,
  'model.not_found': PROVIDER_SETTINGS,
  'model.not_configured': PROVIDER_SETTINGS,
  'agent.tools_unavailable': PROVIDER_SETTINGS,
}
