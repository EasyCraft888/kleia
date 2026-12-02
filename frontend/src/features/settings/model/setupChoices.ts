import type { DocumentsView } from '../api/documents'
import type { KnowledgeView } from '../api/knowledge'
import type { TranscriptionView } from '../api/transcription'

/** The id of the Kleia toolkit in every capability (ADR 0065). */
export const TOOLKIT = 'kleia_toolkit'

/** The capabilities the setup wizard chooses a provider for (E38-15), in its order. */
export const SETUP_CAPABILITIES = ['transcription', 'document_analysis', 'embedding'] as const
export type SetupCapability = (typeof SETUP_CAPABILITIES)[number]

/** A choice of the wizard: a provider id ('' is none: skipped), and its model. */
export interface SetupChoice {
  provider: string
  model: string
}

/** A provider the wizard offers: remote when the content leaves this computer with no consent yet. */
export interface SetupOffer {
  id: string
  remote: boolean
}

/** What the wizard reads of the three sections. */
export interface SetupSections {
  transcription: TranscriptionView
  knowledge: KnowledgeView
  documents: DocumentsView
}

const NONE: SetupChoice = { provider: '', model: '' }

/** What the settings hold now for each capability. */
export function currentChoices(s: SetupSections): Record<SetupCapability, SetupChoice> {
  return {
    transcription: { provider: s.transcription.provider, model: s.transcription.model },
    document_analysis: { provider: s.documents.provider, model: '' },
    embedding: { provider: s.knowledge.embedder.provider, model: s.knowledge.embedder.model },
  }
}

/**
 * What each capability offers: the Kleia toolkit first, when the backend
 * offers it, then the providers already configured. Documents are read by
 * the toolkit alone (ADR 0086); a toolkit on another computer already
 * consented to for documents is no longer remote: its consent is not asked
 * again.
 */
export function offersOf(s: SetupSections): Record<SetupCapability, SetupOffer[]> {
  // A backend without the toolkit sends none: only the providers are offered.
  const withToolkit = (offer: SetupOffer | null, providers: SetupOffer[] | null) => {
    const toolkit = offer ?? undefined
    return [
      ...(toolkit === undefined ? [] : [{ id: toolkit.id, remote: toolkit.remote }]),
      ...(providers ?? []).map((p) => ({ id: p.id, remote: p.remote })),
    ]
  }
  return {
    transcription: withToolkit(s.transcription.toolkit, s.transcription.providers),
    document_analysis: [{ id: TOOLKIT, remote: s.documents.remote && !s.documents.consented }],
    embedding: withToolkit(s.knowledge.toolkit, s.knowledge.providers),
  }
}

/**
 * The choice shown before the user touches it: what the settings hold, or
 * — nothing being chosen — the Kleia toolkit when it answers and is
 * offered, otherwise nothing.
 */
export function preselected(current: SetupChoice, offers: SetupOffer[], toolkitAnswers: boolean): SetupChoice {
  if (current.provider !== '') {
    return current
  }
  return toolkitAnswers && offers.some((o) => o.id === TOOLKIT) ? { provider: TOOLKIT, model: '' } : NONE
}

/** Whether saving `next` changes what the settings hold. */
export const changed = (current: SetupChoice, next: SetupChoice): boolean =>
  next.provider !== current.provider || (next.provider !== '' && next.model.trim() !== current.model)

/** Whether the model of a choice is typed by the user: a third-party provider of transcription or embedding. */
export const takesModel = (capability: SetupCapability, provider: string): boolean =>
  capability !== 'document_analysis' && provider !== '' && provider !== TOOLKIT
