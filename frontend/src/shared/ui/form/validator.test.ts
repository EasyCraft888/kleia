import { describe, expect, it } from 'vitest'
import { validateArgs } from './validator'

const schema = {
  type: 'object',
  required: ['to'],
  properties: {
    to: { type: 'array', items: { type: 'string', format: 'email' } },
    subject: { type: 'string', pattern: '^[^\\r\\n]*$' },
  },
  additionalProperties: false,
}

describe('validateArgs', () => {
  it('finds nothing in valid arguments', () => {
    expect(validateArgs(schema, { to: ['bob@example.test'], subject: 'Lunch' })).toEqual([])
  })
  it('reports an invalid address as the backend does, by path and keyword', () => {
    expect(validateArgs(schema, { to: ['bob@example.test', 'not-an-address'] })).toEqual([
      { instancePath: '/to/1', keyword: 'format', params: { format: 'email' } },
    ])
  })
  it('reports a missing or unknown field', () => {
    const errors = validateArgs(schema, { subject: 'a\nb', extra: 1 })
    expect(errors.map((e) => e.keyword).sort()).toEqual(['additionalProperties', 'pattern', 'required'])
    expect(errors.find((e) => e.keyword === 'required')?.params).toEqual({ missingProperty: 'to' })
  })
})
