import { describe, expect, it } from 'vitest'
import { hostOf, leavesMachine } from './leavesMachine'

describe('leavesMachine', () => {
  it.each([
    ['http://localhost:8765', false, false],
    ['http://127.0.0.1:8765', false, false],
    ['http://127.8.9.10', false, false],
    ['http://[::1]:8765', false, false],
    ['https://toolkit.example.com:8765', false, true],
    ['https://toolkit.example.com:8765', true, false],
    ['http://128.0.0.1', false, true],
    ['not a url', false, true],
  ])('%s, trusted %s: leaves %s', (url, trusted, leaves) => {
    expect(leavesMachine(url, trusted)).toBe(leaves)
  })

  it('names the host', () => {
    expect(hostOf('https://toolkit.example.com:8765/x')).toBe('toolkit.example.com')
    expect(hostOf('nowhere')).toBe('nowhere')
  })
})
