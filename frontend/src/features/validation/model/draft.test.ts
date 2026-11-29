import { describe, expect, it } from 'vitest'
import { draftArgs, draftOf, draftProblems, draftTextOf, errorsOf, replyLine, replyToOf, splitAddresses } from './draft'

const schema = {
  type: 'object',
  properties: {
    account: { type: 'string' },
    to: { type: 'array', items: { type: 'string', format: 'email' } },
    cc: { type: 'array', items: { type: 'string', format: 'email' } },
    bcc: { type: 'array', items: { type: 'string', format: 'email' } },
    subject: { type: 'string' },
    body: { type: 'string' },
  },
}

const proposal = { account: 'work', to: ['bob@example.test'], subject: 'Lunch', body: 'Friday' }

describe('splitAddresses', () => {
  it('splits on commas, semicolons and new lines, trimmed, empties dropped', () => {
    expect(splitAddresses(' a@x.test, b@x.test;c@x.test\nd@x.test ;; ,\n')).toEqual([
      'a@x.test',
      'b@x.test',
      'c@x.test',
      'd@x.test',
    ])
    expect(splitAddresses('   ')).toEqual([])
  })
})

describe('draftTextOf', () => {
  it('joins the proposed recipients', () => {
    expect(draftTextOf({ to: ['a@x.test', 'b@x.test'], cc: 'c@x.test', subject: 'S' })).toEqual({
      to: 'a@x.test, b@x.test',
      cc: 'c@x.test',
      bcc: '',
      subject: 'S',
      body: '',
    })
  })
})

describe('draftArgs', () => {
  it('keeps an untouched proposal identical', () => {
    expect(JSON.stringify(draftArgs(proposal, draftOf(draftTextOf(proposal))))).toBe(JSON.stringify(proposal))
  })
  it('omits an empty cc or bcc the proposal did not have', () => {
    const out = draftArgs(proposal, draftOf({ ...draftTextOf(proposal), bcc: 'e@x.test' }))
    expect(out).toEqual({ ...proposal, bcc: ['e@x.test'] })
    expect('cc' in out).toBe(false)
  })
  it('keeps an emptied cc the proposal had', () => {
    const out = draftArgs({ ...proposal, cc: ['c@x.test'] }, draftOf({ ...draftTextOf(proposal), cc: '' }))
    expect(out['cc']).toEqual([])
  })
  it('drops the unchecked attachments by index, never touching attachmentFiles', () => {
    const files = [{ path: '/d/a.pdf' }, { path: '/d/b.pdf' }, { path: '/d/a.pdf' }]
    const withFiles = { ...proposal, attachments: ['a.pdf', 'b.pdf', 'a.pdf'], attachmentFiles: files }
    const draft = draftOf(draftTextOf(withFiles))
    expect(JSON.stringify(draftArgs(withFiles, draft, new Set()))).toBe(JSON.stringify(withFiles))
    const out = draftArgs(withFiles, draft, new Set([2]))
    expect(out['attachments']).toEqual(['a.pdf', 'b.pdf'])
    expect(out['attachmentFiles']).toBe(files)
    expect(draftArgs(withFiles, draft, new Set([0, 1, 2]))['attachments']).toEqual([])
  })
  it('adds no attachments to a draft without', () => {
    expect('attachments' in draftArgs(proposal, draftOf(draftTextOf(proposal)), new Set([0]))).toBe(false)
  })
})

describe('draftProblems', () => {
  it('points out an invalid address under its field', () => {
    const draft = draftOf({ ...draftTextOf(proposal), cc: 'bob, c@x.test' })
    const problems = draftProblems(schema, draftArgs(proposal, draft), draft)
    expect(problems.noRecipient).toBe(false)
    expect(errorsOf(problems.fields, 'cc')).toHaveLength(1)
    expect(errorsOf(problems.fields, 'to')).toEqual([])
  })
  it('says a draft has no recipient', () => {
    const draft = draftOf({ ...draftTextOf(proposal), to: ' , ' })
    expect(draftProblems(schema, draftArgs(proposal, draft), draft)).toEqual({ fields: [], noRecipient: true })
  })
  it('checks nothing without a schema', () => {
    const draft = draftOf({ ...draftTextOf(proposal), to: 'nope' })
    expect(draftProblems(undefined, draftArgs(proposal, draft), draft).fields).toEqual([])
  })
})

describe('a reply (E10-10)', () => {
  const thread = {
    inReplyTo: '<lunch-3@example.test>',
    references: ['<lunch-1@example.test>', '<lunch-3@example.test>'],
  }
  const reply = { ...proposal, inReplyTo: 'work.s1:v1.7.42.INBOX', thread }

  it('keeps the threading and the original in the edited arguments, as proposed', () => {
    const out = draftArgs(reply, draftOf({ ...draftTextOf(reply), body: 'Friday it is.' }))
    expect(out['thread']).toEqual(thread)
    expect(out['inReplyTo']).toBe('work.s1:v1.7.42.INBOX')
  })

  it('never renders the threading in the draft text', () => {
    const text = Object.values(draftTextOf(reply)).join('\n')
    expect(text).not.toContain('lunch-')
    expect(text).not.toContain('work.s1')
  })

  it('reads the original from the details, the date as a day of the locale', () => {
    const details = { from: 'a@x.test', replyFrom: 'Bob', replySubject: 'Lunch', replyDate: '2026-11-20T12:00:00Z' }
    expect(replyToOf(details, 'en')).toEqual({ from: 'Bob', subject: 'Lunch', date: 'Nov 20, 2026' })
    expect(replyToOf(details, 'fr')?.date).toBe('20 nov. 2026')
    expect(replyToOf({ ...details, replyDate: 'soon' }, 'en')?.date).toBe('soon')
    expect(replyToOf({ ...details, replyDate: '' }, 'en')?.date).toBe('')
  })

  it('writes the original on one line, leaving out the empty parts', () => {
    expect(replyLine({ from: 'Bob', subject: 'Lunch', date: 'Nov 20, 2026' })).toBe('Bob — Lunch — Nov 20, 2026')
    expect(replyLine({ from: '', subject: 'Lunch', date: '' })).toBe('Lunch')
    expect(replyLine({ from: 'Bob', subject: '', date: 'Nov 20, 2026' })).toBe('Bob — Nov 20, 2026')
  })

  it('is no reply without the original in the details', () => {
    expect(replyToOf({ from: 'a@x.test' }, 'en')).toBeUndefined()
    expect(replyToOf(undefined, 'en')).toBeUndefined()
    expect(replyToOf({ replySubject: 'Lunch' }, 'en')).toEqual({ from: '', subject: 'Lunch', date: '' })
  })
})
