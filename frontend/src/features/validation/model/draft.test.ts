import { describe, expect, it } from 'vitest'
import { draftArgs, draftOf, draftProblems, draftTextOf, errorsOf, splitAddresses } from './draft'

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
