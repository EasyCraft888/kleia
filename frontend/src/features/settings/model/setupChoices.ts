import type { DocumentsView } from '../api/documents'
import type { KnowledgeView } from '../api/knowledge'
import type { LightModelView } from '../api/lightModel'
import type { TranscriptionView } from '../api/transcription'

/** The id of the Kleia toolkit in every capability (ADR 0065). */
export const TOOLKIT = 'kleia_toolkit'

/**
 * The capabilities the setup wizard chooses a provider for (E38-15), in its
 * order; the light model of the micro-features last (ADR 0098).
 */
export const SETUP_CAPABILITIES = ['transcription', 'document_analysis', 'embedding', 'light_model'] as const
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

/** What the wizard reads of the sections. */
export interface SetupSections {
  transcription: TranscriptionView
  knowledge: KnowledgeView
  documents: DocumentsView
  lightModel: LightModelView
}

const NONE: SetupChoice = { provider: '', model: '' }

/** What the settings hold now for each capability. */
export function currentChoices(s: SetupSections): Record<SetupCapability, SetupChoice> {
  return {
    transcription: { provider: s.transcription.provider, model: s.transcription.model },
    document_analysis: { provider: s.documents.provider, model: '' },
    embedding: { provider: s.knowledge.embedder.provider, model: s.knowledge.embedder.model },
    light_model: { provider: s.lightModel.provider, model: s.lightModel.model },
  }
}

/**
 * What each capability offers: the Kleia toolkit first, when the backend
 * offers it, then the providers already configured. Documents are read by
 * the toolkit alone (ADR 0086); a toolkit on another computer already
 * consented to for documents is no longer remote: its consent is not asked
 * again. The light model offers the toolkit when it advertises one, and
 * asks no consent: switching a micro-feature on is the consent (ADR 0098).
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
    light_model: [
      ...(s.lightModel.toolkitAdvertises ? [{ id: TOOLKIT, remote: false }] : []),
      ...(s.lightModel.providers ?? []).map((id) => ({ id, remote: false })),
    ],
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

/**
 * Whether the light model is left to follow the toolkit: the toolkit is
 * chosen for it, nothing is saved for it yet, and another capability uses
 * the toolkit — an unset light model then is the toolkit's (ADR 0098), so
 * nothing is written.
 */
export const lightModelFollowsToolkit = (
  current: Record<SetupCapability, SetupChoice>,
  choices: Record<SetupCapability, SetupChoice>,
): boolean =>
  choices.light_model.provider === TOOLKIT &&
  current.light_model.provider === '' &&
  SETUP_CAPABILITIES.some((c) => c !== 'light_model' && choices[c].provider === TOOLKIT)

/** Whether the model of a choice is typed by the user: a third-party provider of transcription, embedding or the light model. */
export const takesModel = (capability: SetupCapability, provider: string): boolean =>
  capability !== 'document_analysis' && provider !== '' && provider !== TOOLKIT
