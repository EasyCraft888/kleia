import { describe, expect, it } from 'vitest'
import type { DocumentsView } from '../api/documents'
import type { KnowledgeView } from '../api/knowledge'
import {
  attachmentModules,
  draftOf,
  emailDestinations,
  hasEmailSources,
  invalidSenders,
  monthsBefore,
  newDraft,
  senders,
  sourceOf,
  validSender,
} from './emailSource'

describe('monthsBefore', () => {
  const today = new Date(2026, 10, 26, 12, 0)
  it('writes the fixed date of each preset', () => {
    expect(monthsBefore(today, 3)).toBe('2026-08-26')
    expect(monthsBefore(today, 6)).toBe('2026-05-26')
    expect(monthsBefore(today, 12)).toBe('2025-11-26')
  })
  it('takes the last day of a shorter month', () => {
    expect(monthsBefore(new Date(2026, 4, 31), 3)).toBe('2026-02-28')
    expect(monthsBefore(new Date(2024, 4, 31), 3)).toBe('2024-02-29')
    expect(monthsBefore(new Date(2026, 1, 15), 3)).toBe('2025-11-15')
  })
  it('starts a new draft 12 months ago', () => {
    expect(newDraft(today)).toEqual({
      account: '',
      folders: [],
      include: '',
      exclude: '',
      since: '2025-11-26',
      people: { include: [], exclude: [] },
    })
  })
})

describe('validSender', () => {
  it.each(['ana@example.com', '@example.com', '@sub.exa-mple.fr', 'é@exämple.de'])('accepts %s', (v) => {
    expect(validSender(v)).toBe(true)
  })
  it.each([
    'ana@',
    'ana',
    '@',
    '@-bad.com',
    '@a..b',
    'a b@c.d',
    '<a>@c.d',
    '@a_b.com',
    'a\u0085b@c.d',
    'a\u009fb@c.d',
    '@ex½.com',
    '@exⅣ.com',
  ])('refuses %s', (v) => {
    expect(validSender(v)).toBe(false)
  })
})

describe('a draft and its source', () => {
  it('splits the senders typed', () => {
    expect(senders(' a@b.c, @d.e\nf@g.h; ')).toEqual(['a@b.c', '@d.e', 'f@g.h'])
  })
  it('saves exactly the rules chosen, and reads them back', () => {
    const draft = {
      account: 'work',
      folders: ['INBOX'],
      include: 'boss@work.example',
      exclude: '@news.example',
      since: '2026-05-26',
      people: { include: [], exclude: [] },
    }
    const source = sourceOf(draft)
    expect(source).toEqual({
      account: 'work',
      include: [
        { dimension: 'folder', value: 'INBOX' },
        { dimension: 'sender', value: 'boss@work.example' },
        { dimension: 'since', value: '2026-05-26' },
      ],
      exclude: [{ dimension: 'sender', value: '@news.example' }],
    })
    expect(draftOf(source)).toMatchObject(draft)
    expect(sourceOf(draftOf(source))).toEqual(source)
    expect(sourceOf({ ...draft, since: '', include: '', exclude: '' }).include).toEqual([
      { dimension: 'folder', value: 'INBOX' },
    ])
    expect(draftOf({ account: 'work', include: [], exclude: [] }).since).toBe('')
  })
  it('saves the contacts and groups named, and reads them back', () => {
    const source = {
      account: 'work',
      include: [{ dimension: 'contact', value: 'people.s:ana' }],
      exclude: [{ dimension: 'contact_group', value: 'people.s:family' }],
    }
    const draft = draftOf(source)
    expect(draft.people).toEqual({ include: source.include, exclude: source.exclude })
    expect(sourceOf(draft)).toEqual(source)
  })
  it('keeps the rules the dialog does not show, and the since values while the date is unchanged', () => {
    const source = {
      account: 'work',
      include: [
        { dimension: 'folder', value: 'INBOX' },
        { dimension: 'since', value: '2026-03-01' },
        { dimension: 'since', value: '2026-01-01' },
        { dimension: 'subject', value: 'future' },
      ],
      exclude: [
        { dimension: 'folder', value: 'Personal' },
        { dimension: 'sender', value: '@news.example' },
      ],
    }
    const draft = draftOf(source)
    expect(draft.since).toBe('2026-01-01')
    const byRule = (a: { dimension: string; value: string }, b: { dimension: string; value: string }) =>
      `${a.dimension}=${a.value}`.localeCompare(`${b.dimension}=${b.value}`)
    const same = sourceOf(draft)
    expect([...same.include].sort(byRule)).toEqual([...source.include].sort(byRule))
    expect([...same.exclude].sort(byRule)).toEqual([...source.exclude].sort(byRule))
    const edited = sourceOf({ ...draft, since: '2025-06-01', folders: [] })
    expect(edited.include).toEqual([
      { dimension: 'since', value: '2025-06-01' },
      { dimension: 'subject', value: 'future' },
    ])
    expect(edited.exclude).toContainEqual({ dimension: 'folder', value: 'Personal' })
    expect(sourceOf({ ...draft, since: '' }).include.filter((r) => r.dimension === 'since')).toEqual([])
  })
  it('lists the senders the backend would refuse', () => {
    expect(
      invalidSenders({
        account: 'w',
        folders: [],
        include: 'ok@a.b, bad@',
        exclude: 'worse',
        since: '',
        people: { include: [], exclude: [] },
      }),
    ).toEqual(['bad@', 'worse'])
  })
})

describe('where the emails go', () => {
  const view = (patch: Partial<KnowledgeView>) =>
    ({
      scopes: [{ id: 'default', name: 'Default', default: true, sources: [], emails: [] }],
      providers: [
        { id: 'openai', remote: true },
        { id: 'lmstudio', remote: false },
      ],
      toolkit: null,
      embedder: { provider: 'lmstudio', model: 'm', dimensions: 1 },
      store: { kind: '', url: '', collection: '', trusted: false, remote: false, consentedAt: '', error: '' },
      ...patch,
    }) as unknown as KnowledgeView
  const name = (id: string) => `<${id}>`
  it('names the remote embedder and the remote store', () => {
    expect(emailDestinations(view({}), name)).toEqual([])
    expect(emailDestinations(view({ embedder: { provider: '', model: '', dimensions: 0 } }), name)).toEqual([])
    expect(emailDestinations(view({ embedder: { provider: 'openai', model: 'm', dimensions: 1 } }), name)).toEqual([
      { host: '<openai>', attachments: false },
    ])
    const remoteStore = {
      kind: 'qdrant',
      url: 'https://q.example:6333',
      collection: 'k',
      trusted: false,
      remote: true,
      consentedAt: '',
      error: '',
    }
    expect(
      emailDestinations(
        view({
          toolkit: { id: 'kleia_toolkit', remote: true },
          embedder: { provider: 'kleia_toolkit', model: '', dimensions: 1 },
          store: remoteStore,
        }),
        name,
      ),
    ).toEqual([
      { host: '<kleia_toolkit>', attachments: false },
      { host: 'q.example', attachments: false },
    ])
  })
  it('names the remote document modules with their consent that read the attachments', () => {
    const documents = {
      types: [
        { type: 'pdf', modules: ['local_ocr', 'cloud_ocr', 'unconsented'] },
        { type: 'image', modules: ['vision'] },
        { type: 'office', modules: ['cloud_ocr', 'kleia_toolkit'] },
        { type: 'other', modules: ['elsewhere'] },
        { type: 'ebook', modules: null },
      ],
      modules: [
        { id: 'local_ocr', remote: false, consented: false },
        { id: 'cloud_ocr', remote: true, consented: true },
        { id: 'unconsented', remote: true, consented: false },
        { id: 'vision', remote: true, consented: true },
        { id: 'kleia_toolkit', remote: true, consented: true },
        { id: 'elsewhere', remote: true, consented: true },
      ],
    } as unknown as DocumentsView
    expect(attachmentModules(undefined)).toEqual([])
    expect(attachmentModules(documents)).toEqual(['cloud_ocr', 'kleia_toolkit'])
    expect(emailDestinations(view({}), name, ['Cloud OCR'])).toEqual([{ host: 'Cloud OCR', attachments: true }])
  })
  it('tells whether a scope holds an email source', () => {
    expect(hasEmailSources(view({}))).toBe(false)
    expect(hasEmailSources(view({ scopes: null }))).toBe(false)
    expect(
      hasEmailSources(
        view({
          scopes: [
            {
              id: 'd',
              name: 'D',
              default: true,
              sources: [],
              emails: [{ account: 'w', include: [], exclude: [] }],
              contacts: [],
            },
          ],
        }),
      ),
    ).toBe(true)
  })
})
