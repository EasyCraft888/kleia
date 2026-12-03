import { describe, expect, it } from 'vitest'
import { domainWithin, hasEntries, isDomain, kindsOf, withEntries } from './constraints'

describe('the domains of a rule', () => {
  it('accepts a host name or an IP address, never an address with a scheme, a path or a space', () => {
    for (const domain of ['example.com', 'a.github.io', '203.0.113.10', '2001:db8::1', 'bücher.example']) {
      expect(isDomain(domain)).toBe(true)
    }
    for (const domain of [
      'https://example.com',
      'example.com/path',
      'bad host.com',
      '.example.com',
      'example.com.',
      'a..b',
      '',
    ]) {
      expect(isDomain(domain)).toBe(false)
    }
  })

  it('stays within the ceiling: one of its domains or a subdomain', () => {
    const ceiling = { domains: ['example.com'] }
    expect(domainWithin('example.com', ceiling)).toBe(true)
    expect(domainWithin('API.example.com', ceiling)).toBe(true)
    expect(domainWithin('notexample.com', ceiling)).toBe(false)
    expect(domainWithin('example.org', undefined)).toBe(true)
  })

  it('is a kind of constraint like the others', () => {
    expect(kindsOf(['domains', 'unknown'])).toEqual(['domains'])
    const next = withEntries({ outside: 'forbidden' }, 'domains', ['example.com'])
    expect(next).toEqual({ outside: 'forbidden', domains: ['example.com'] })
    expect(hasEntries(next)).toBe(true)
    expect(withEntries(next, 'domains', [])).toBeNull()
  })
})
