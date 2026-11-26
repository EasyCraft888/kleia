import { DocumentModuleState, type DocumentRoutes, type DocumentsView } from '../api/documents'
import type { KnowledgeView } from '../api/knowledge'
import type { TranscriptionView } from '../api/transcription'

/** The id of the Kleia toolkit in every capability (ADR 0065). */
export const TOOLKIT = 'kleia_toolkit'

/** The capabilities the setup wizard chooses a provider for (E38-15), in its order. */
export const SETUP_CAPABILITIES = ['transcription', 'document_analysis', 'embedding'] as const
export type SetupCapability = (typeof SETUP_CAPABILITIES)[number]

/**
 * The document table is kept as the settings hold it: it is neither empty
 * nor one module for every type, so the wizard offers to leave it alone.
 */
export const KEEP = '*keep'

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

/** The routing table of the section, every type with its modules. */
export const tableOf = (view: DocumentsView): DocumentRoutes =>
  Object.fromEntries((view.types ?? []).map((t) => [t.type, t.modules ?? []]))

/** The table the wizard saves: every type read by `id` alone, or by nothing when `id` is ''. */
export const everyType = (view: DocumentsView, id: string): DocumentRoutes =>
  Object.fromEntries((view.types ?? []).map((t) => [t.type, id === '' ? [] : [id]]))

/** The document table as one choice: '' empty, a module id when it reads every type alone, KEEP otherwise. */
function documentsChoice(view: DocumentsView): SetupChoice {
  const lists = (view.types ?? []).map((t) => t.modules ?? [])
  if (lists.every((ids) => ids.length === 0)) {
    return NONE
  }
  const first = lists[0]?.[0] ?? ''
  const one = lists.every((ids) => ids.length === 1 && ids[0] === first)
  return { provider: one ? first : KEEP, model: '' }
}

/** What the settings hold now for each capability. */
export function currentChoices(s: SetupSections): Record<SetupCapability, SetupChoice> {
  return {
    transcription: { provider: s.transcription.provider, model: s.transcription.model },
    document_analysis: documentsChoice(s.documents),
    embedding: { provider: s.knowledge.embedder.provider, model: s.knowledge.embedder.model },
  }
}

/**
 * What each capability offers: the Kleia toolkit first, when the backend
 * offers it, then the providers already configured — for documents, the
 * ready modules. A remote document module already consented to is no
 * longer remote: its consent is not asked again.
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
  const modules = s.documents.modules ?? []
  const toolkitModule = modules.filter((m) => m.id === TOOLKIT)
  const others = modules.filter((m) => m.id !== TOOLKIT && m.state === DocumentModuleState.DocumentModuleReady)
  return {
    transcription: withToolkit(s.transcription.toolkit, s.transcription.providers),
    document_analysis: [...toolkitModule, ...others].map((m) => ({ id: m.id, remote: m.remote && !m.consented })),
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
  capability !== 'document_analysis' && provider !== '' && provider !== TOOLKIT && provider !== KEEP
