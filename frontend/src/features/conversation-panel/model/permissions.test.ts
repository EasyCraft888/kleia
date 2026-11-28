import { describe, expect, it } from 'vitest'
import { actionKey, byModule } from './permissions'

const tool = (name: string, module: string) => ({
  tool: name,
  module,
  level: 'confirm',
  defaultLevel: 'confirm',
  differs: false,
  allowed: ['confirm', 'forbidden'],
  grantable: true,
})

describe('tools by module', () => {
  it('groups them, the general tools last', () => {
    const groups = byModule([
      tool('notes.add', 'notes'),
      tool('ask_user', ''),
      tool('email.send', 'email'),
      tool('notes.read', 'notes'),
    ])
    expect(groups.map((g) => g.module)).toEqual(['email', 'notes', ''])
    expect(groups[1]?.tools.map((t) => t.tool)).toEqual(['notes.add', 'notes.read'])
  })

  it('names the action of a tool', () => {
    expect(actionKey('email.send')).toBe('settings.permissions.actions.email_send')
  })
})
