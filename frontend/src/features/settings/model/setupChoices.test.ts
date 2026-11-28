import { describe, expect, it } from 'vitest'
import { DocumentModuleState, type DocumentsView } from '../api/documents'
import {
  changed,
  currentChoices,
  KEEP,
  offersOf,
  preselected,
  takesModel,
  TOOLKIT,
  type SetupSections,
} from './setupChoices'

const documents = (routes: Record<string, string[]>): DocumentsView => ({
  types: Object.entries(routes).map(([type, modules]) => ({ type, modules })),
  modules: [
    { id: TOOLKIT, remote: true, state: DocumentModuleState.DocumentModuleReady, consented: true },
    { id: 'cloud_ocr', remote: true, state: DocumentModuleState.DocumentModuleNotConfigured, consented: false },
  ],
})

const sections = (routes: Record<string, string[]>): SetupSections =>
  ({
    transcription: { provider: 'openai', model: 'whisper-1', providers: null, toolkit: null },
    knowledge: {
      embedder: { provider: '', model: '', dimensions: 0 },
      providers: [{ id: 'openai', remote: true }],
      toolkit: null,
    },
    documents: documents(routes),
  }) as unknown as SetupSections

describe('setup choices', () => {
  it('reads the document table as one choice', () => {
    expect(currentChoices(sections({ pdf: [], image: [] })).document_analysis.provider).toBe('')
    expect(currentChoices(sections({ pdf: [TOOLKIT], image: [TOOLKIT] })).document_analysis.provider).toBe(TOOLKIT)
    expect(currentChoices(sections({ pdf: [TOOLKIT], image: [] })).document_analysis.provider).toBe(KEEP)
  })

  it('offers no toolkit the backend does not send, and no module that is not ready', () => {
    const offers = offersOf(sections({ pdf: [] }))
    expect(offers.transcription).toEqual([])
    expect(offers.embedding).toEqual([{ id: 'openai', remote: true }])
    // A remote module already consented to asks no consent again.
    expect(offers.document_analysis).toEqual([{ id: TOOLKIT, remote: false }])
  })

  it('keeps what the settings hold over the toolkit', () => {
    const offers = [{ id: TOOLKIT, remote: false }]
    expect(preselected({ provider: 'openai', model: 'm' }, offers, true)).toEqual({ provider: 'openai', model: 'm' })
    expect(preselected({ provider: '', model: '' }, offers, true)).toEqual({ provider: TOOLKIT, model: '' })
    expect(preselected({ provider: '', model: '' }, [], true)).toEqual({ provider: '', model: '' })
    expect(preselected({ provider: '', model: '' }, offers, false)).toEqual({ provider: '', model: '' })
  })

  it('tells a change and a typed model', () => {
    expect(changed({ provider: 'openai', model: 'a' }, { provider: 'openai', model: ' a ' })).toBe(false)
    expect(changed({ provider: 'openai', model: 'a' }, { provider: 'openai', model: 'b' })).toBe(true)
    expect(changed({ provider: '', model: '' }, { provider: '', model: 'x' })).toBe(false)
    expect(takesModel('transcription', 'openai')).toBe(true)
    expect(takesModel('embedding', TOOLKIT)).toBe(false)
    expect(takesModel('document_analysis', 'cloud_ocr')).toBe(false)
  })
})
