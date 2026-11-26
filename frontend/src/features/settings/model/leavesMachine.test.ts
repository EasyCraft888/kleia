import { describe, expect, it } from 'vitest'
import { hostOf, leavesMachine } from './leavesMachine'

describe('leavesMachine', () => {
  it.each([
    ['http://localhost:6333', false, false],
    ['http://127.0.0.1:6333', false, false],
    ['http://127.8.9.10', false, false],
    ['http://[::1]:6333', false, false],
    ['https://qdrant.example.com:6333', false, true],
    ['https://qdrant.example.com:6333', true, false],
    ['http://128.0.0.1', false, true],
    ['not a url', false, true],
  ])('%s, trusted %s: leaves %s', (url, trusted, leaves) => {
    expect(leavesMachine(url, trusted)).toBe(leaves)
  })

  it('names the host', () => {
    expect(hostOf('https://qdrant.example.com:6333/x')).toBe('qdrant.example.com')
    expect(hostOf('nowhere')).toBe('nowhere')
  })
})
