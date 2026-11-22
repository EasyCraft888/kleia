import { describe, expect, it } from 'vitest'
import { connectFieldsOf, fingerprint, withoutFilled } from './connect'

const schema = {
  type: 'object',
  properties: {
    clientId: { type: 'string' },
    clientsecret: { type: 'string', format: 'password' },
    refreshtoken: { type: 'string', format: 'password' },
    address: { type: 'string', format: 'email' },
  },
}
const ui = { 'ui:order': ['clientId'], address: { 'ui:widget': 'connect' }, refreshtoken: { 'ui:widget': 'hidden' } }

describe('the connect step of a kind', () => {
  it('lists what the sign-in fills in, and its secrets', () => {
    expect(connectFieldsOf(schema, ui)).toEqual({ filled: ['address', 'refreshtoken'], secrets: ['/refreshtoken'] })
  })

  it('is none without a connect widget', () => {
    expect(connectFieldsOf(schema, { refreshtoken: { 'ui:widget': 'hidden' } })).toBeUndefined()
    expect(connectFieldsOf(schema, undefined)).toBeUndefined()
  })

  it('fingerprints what the sign-in was made with, not what it filled in nor the secrets', () => {
    const fields = connectFieldsOf(schema, ui)
    if (fields === undefined) {
      throw new Error('no connect step')
    }
    const secrets = ['/clientsecret', '/refreshtoken']
    const a = fingerprint({ clientId: 'c1', clientsecret: 's', address: 'a@x.test' }, fields, secrets)
    expect(fingerprint({ address: 'b@x.test', clientId: 'c1' }, fields, secrets)).toBe(a)
    expect(fingerprint({ clientId: 'c2' }, fields, secrets)).not.toBe(a)
    expect(fingerprint(null, fields, secrets)).toBe('{}')
    expect(withoutFilled({ clientId: 'c1', address: 'a@x.test' }, fields)).toEqual({ clientId: 'c1' })
    expect(withoutFilled('x', fields)).toEqual({})
  })
})
