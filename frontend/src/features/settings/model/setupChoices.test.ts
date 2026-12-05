import { describe, expect, it } from 'vitest'
import type { DocumentsView } from '../api/documents'
import {
  changed,
  currentChoices,
  lightModelFollowsToolkit,
  offersOf,
  preselected,
  takesModel,
  TOOLKIT,
  type SetupChoice,
  type SetupSections,
} from './setupChoices'

const documents = (view: Partial<DocumentsView>): DocumentsView => ({
  provider: '',
  remote: false,
  consented: false,
  types: ['pdf', 'image', 'office', 'ebook'],
  ...view,
})

const sections = (view: Partial<DocumentsView>, toolkitAdvertises = false): SetupSections =>
  ({
    transcription: { provider: 'openai', model: 'whisper-1', providers: null, toolkit: null },
    knowledge: {
      embedder: { provider: '', model: '', dimensions: 0 },
      providers: [{ id: 'openai', remote: true }],
      toolkit: null,
    },
    documents: documents(view),
    lightModel: { provider: '', model: '', providers: ['openai'], toolkitAdvertises },
  }) as unknown as SetupSections

describe('setup choices', () => {
  it('reads who reads documents as one choice', () => {
    expect(currentChoices(sections({})).document_analysis.provider).toBe('')
    expect(currentChoices(sections({ provider: TOOLKIT })).document_analysis.provider).toBe(TOOLKIT)
  })

  it('offers no toolkit the backend does not send, and the toolkit alone for documents', () => {
    const offers = offersOf(sections({}))
    expect(offers.transcription).toEqual([])
    expect(offers.embedding).toEqual([{ id: 'openai', remote: true }])
    expect(offers.document_analysis).toEqual([{ id: TOOLKIT, remote: false }])
    expect(offers.light_model).toEqual([{ id: 'openai', remote: false }])
    // A toolkit on another computer asks the consent, once.
    expect(offersOf(sections({ remote: true })).document_analysis).toEqual([{ id: TOOLKIT, remote: true }])
    expect(offersOf(sections({ remote: true, consented: true })).document_analysis).toEqual([
      { id: TOOLKIT, remote: false },
    ])
  })

  it('offers the toolkit for the light model when it advertises one, never asking a consent', () => {
    expect(offersOf(sections({}, true)).light_model).toEqual([
      { id: TOOLKIT, remote: false },
      { id: 'openai', remote: false },
    ])
    expect(currentChoices(sections({})).light_model).toEqual({ provider: '', model: '' })
  })

  it('leaves the light model to follow the toolkit another capability uses', () => {
    const none: SetupChoice = { provider: '', model: '' }
    const toolkit: SetupChoice = { provider: TOOLKIT, model: '' }
    const current = { transcription: none, document_analysis: none, embedding: none, light_model: none }
    expect(lightModelFollowsToolkit(current, { ...current, transcription: toolkit, light_model: toolkit })).toBe(true)
    expect(lightModelFollowsToolkit(current, { ...current, light_model: toolkit })).toBe(false)
    expect(
      lightModelFollowsToolkit(
        { ...current, light_model: { provider: 'openai', model: 'm' } },
        {
          ...current,
          transcription: toolkit,
          light_model: toolkit,
        },
      ),
    ).toBe(false)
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
