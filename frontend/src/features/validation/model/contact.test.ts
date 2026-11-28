import { describe, expect, it } from 'vitest'
import { contactChangeOf } from './contact'

const details = { contactName: 'Ana Lima', contactAccount: 'work', contactFields: 'jobTitle, nope, emails' }

describe('contactChangeOf', () => {
  it('is undefined for another tool', () => {
    expect(contactChangeOf('calendar.create', details)).toBeUndefined()
  })

  it('reads the details, known fields only', () => {
    expect(contactChangeOf('contacts.update', details)).toEqual({
      action: 'update',
      name: 'Ana Lima',
      account: 'work',
      fields: ['jobTitle', 'emails'],
      replacesList: true,
    })
    expect(contactChangeOf('contacts.update', null)).toMatchObject({
      name: '',
      account: '',
      fields: [],
      replacesList: false,
    })
  })

  it('follows the form of a creation edited since it was prepared', () => {
    const prepared = { account: 'work', displayName: 'Ana' }
    const named = (current: Record<string, unknown>) =>
      contactChangeOf('contacts.create', details, { prepared, current })?.name
    expect(named(prepared)).toBe('Ana Lima')
    expect(named({ account: 'work', givenName: 'Ana', familyName: 'Roy' })).toBe('Ana Roy')
    expect(named({ account: 'work', organization: 'Acme' })).toBe('Acme')
    expect(named({ account: 'work', emails: [{ address: 'ana@example.test' }] })).toBe('ana@example.test')
    expect(named({ account: 'work' })).toBe('')
    const change = contactChangeOf('contacts.create', details, { prepared, current: { ...prepared, phones: [] } })
    expect(change).toMatchObject({ fields: ['displayName', 'phones'], replacesList: false })
  })

  it('keeps the name an update read, whatever the form holds', () => {
    const prepared = { id: 'work:c1', account: 'work', version: 'v1', notes: 'x' }
    const change = contactChangeOf('contacts.update', details, { prepared, current: { ...prepared, displayName: 'B' } })
    expect(change).toMatchObject({ name: 'Ana Lima', fields: ['displayName', 'notes'] })
  })
})
