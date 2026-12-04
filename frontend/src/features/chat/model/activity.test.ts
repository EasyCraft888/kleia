import { describe, expect, it } from 'vitest'
import { createI18n } from '@/shared/i18n'
import { activity, activityLine } from './activity'
import type { ToolCall, ToolStatus } from './thread'

const english = createI18n('en').t
const french = createI18n('fr').t

const sending = (status: ToolStatus, extra: Partial<ToolCall> = {}): ToolCall => ({
  id: '1',
  name: 'email.send',
  args: { subject: 'Q3 quote' },
  status,
  known: true,
  object: 'Q3 quote',
  ...extra,
})

describe('activity (F1-8)', () => {
  it('reads a known call as its verb and its object', () => {
    expect(activity(sending('success'), english)).toEqual({ verb: 'Sent email', object: 'Q3 quote' })
    expect(activity(sending('running'), english)).toEqual({ verb: 'Sending email', object: 'Q3 quote' })
  })

  it('reads a call without object as its verb alone', () => {
    const listed: ToolCall = { id: '1', name: 'tasks.list', args: {}, status: 'success', known: true }
    expect(activity(listed, english)).toEqual({ verb: 'Listed tasks' })
    expect(activity({ ...listed, object: '' }, english)).toEqual({ verb: 'Listed tasks' })
  })

  it('reads a tool Kleia does not know by its name, never with an object', () => {
    const unknown = sending('success', { name: 'github.search_issues' })
    delete unknown.known
    expect(activity(unknown, english)).toEqual({ verb: 'Used tool github.search_issues' })
    expect(activity({ ...unknown, status: 'running' }, english)).toEqual({ verb: 'Using tool github.search_issues' })
    // Only the backend tells a tool is known, even when the locale has its verbs.
    expect(activity({ ...sending('success'), known: false }, english)).toEqual({ verb: 'Used tool email.send' })
  })

  it.each<[ToolStatus, string]>([
    ['success', 'Sent email · Q3 quote'],
    ['running', 'Sending email · Q3 quote'],
    ['awaiting', 'Sending email · Q3 quote'],
    ['refused', 'Sending email · Q3 quote — refused'],
    ['error', 'Sending email · Q3 quote — failed'],
    ['stopped', 'Sending email · Q3 quote — stopped'],
  ])('reads a %s call as one line', (status, line) => {
    expect(activityLine(sending(status), english)).toBe(line)
  })

  it('reads a stopped call without object, and an unknown one, with the outcome', () => {
    const waited: ToolCall = { id: '1', name: 'core.subagent_wait', args: {}, status: 'stopped', known: true }
    expect(activityLine(waited, english)).toBe('Waiting for sub-agents — stopped')
    const unknown: ToolCall = { id: '1', name: 'github.search_issues', args: {}, status: 'refused' }
    expect(activityLine(unknown, english)).toBe('Using tool github.search_issues — refused')
  })

  it('keeps the object as the text it is', () => {
    const object = '<b>[Q3](https://example.com)</b> {{verb}} $t(tool.name)'
    expect(activityLine(sending('success', { object }), english)).toBe(`Sent email · ${object}`)
  })

  it('is translated', () => {
    expect(activityLine(sending('success', { object: 'Devis T3' }), french)).toBe('E-mail envoyé · Devis T3')
    expect(activityLine(sending('refused', { object: 'Devis T3' }), french)).toBe(
      'Envoi de l’e-mail · Devis T3 — refusé',
    )
    expect(activityLine({ id: '1', name: 'mcp.tool', args: {}, status: 'success' }, french)).toBe(
      'Outil utilisé : mcp.tool',
    )
  })
})
