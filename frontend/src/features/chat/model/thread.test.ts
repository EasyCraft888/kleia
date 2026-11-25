import { describe, expect, it } from 'vitest'
import { apply, EMPTY, fromState, progress, sent, toAttachment, toolStatus } from './thread'

const ev = (kind: string, extra: object = {}) => ({ conversation: 'c', kind, ...extra })

describe('thread', () => {
  it('streams text into the assistant turn', () => {
    let t = sent(EMPTY, 'hi', new Date())
    t = apply(t, ev('text', { text: 'Hel' }))
    t = apply(t, ev('text', { text: 'lo' }))
    expect(t.turns.map((x) => [x.role, x.text])).toEqual([
      ['user', 'hi'],
      ['assistant', 'Hello'],
    ])
    expect(t.running).toBe(true)
    t = apply(t, ev('finished', { usage: { inputTokens: 1, outputTokens: 2 } }))
    expect(t.running).toBe(false)
    expect(t.error).toBeUndefined()
  })

  it('tracks tool calls through validation to their outcome', () => {
    let t = sent(EMPTY, 'send it', new Date())
    t = apply(t, ev('tool_call_started', { toolCall: { id: '1', name: 'email.send', args: '{"to":"a"}' } }), 1000)
    expect(progress(t)).toEqual({ step: 1, activity: 'email.send' })
    t = apply(t, ev('approval_requested', { approval: { id: 'a', tool: 'email.send', chain: ['agent:agent'] } }))
    expect(t.turns[1]?.toolCalls[0]).toMatchObject({ status: 'awaiting', args: { to: 'a' } })
    t = apply(t, ev('approval_resolved', { approval: { id: 'a', verdict: 'rejected' } }))
    t = apply(t, ev('tool_call_finished', { toolCall: { id: '1', name: 'email.send', status: 'rejected', durationMs: 400 } }))
    expect(t.turns[1]?.toolCalls[0]).toMatchObject({ status: 'refused', durationMs: 400 })
    t = apply(t, ev('text', { text: 'Not sent.' }))
    expect(progress(t)).toEqual({ step: 2, activity: 'writing' })
  })

  it('shows the progress of a running call, and the code of its failure (E13-6, E13-1)', () => {
    let t = sent(EMPTY, 'transcribe', new Date())
    t = apply(t, ev('tool_call_started', { toolCall: { id: '1', name: 'transcribe.file', args: '{}' } }), 1000)
    t = apply(t, ev('tool_call_progress', { toolCall: { id: '1', name: '', progress: 42 } }))
    expect(t.turns[1]?.toolCalls[0]?.progress).toBe(42)
    t = apply(t, ev('tool_call_progress', { toolCall: { id: '1', name: '' } }))
    expect(t.turns[1]?.toolCalls[0]?.progress).toBe(42)
    t = apply(
      t,
      ev('tool_call_finished', {
        toolCall: { id: '1', name: 'transcribe.file', status: 'failed', error: { code: 'cli.binary_missing', params: { binary: 'gh' } } },
      }),
    )
    expect(t.turns[1]?.toolCalls[0]?.error).toEqual({ code: 'cli.binary_missing', params: { binary: 'gh' } })
    t = apply(t, ev('tool_call_progress', { toolCall: { id: '1', name: '', progress: 99 } }))
    expect(t.turns[1]?.toolCalls[0]?.progress).toBe(42)
  })

  it('keeps the error code and the taint', () => {
    let t = apply(sent(EMPTY, 'x', new Date()), ev('contaminated'))
    t = apply(t, ev('finished', { error: { code: 'agent.turn_limit', params: { max: '20' } } }))
    expect(t.tainted).toBe(true)
    expect(t.error).toEqual({ code: 'agent.turn_limit', params: { max: '20' } })
  })

  it('maps backend statuses', () => {
    expect(['success', 'rejected', 'forbidden', 'failed', 'timeout', undefined].map(toolStatus)).toEqual([
      'success',
      'refused',
      'refused',
      'error',
      'error',
      'running',
    ])
  })

  it('loads a stored conversation', () => {
    const t = fromState({
      id: 'c',
      title: 'x',
      tainted: true,
      running: false,
      currency: 'EUR',
      messages: [
        { role: 'user', text: 'hi', at: '2026-11-21T09:18:00Z' },
        {
          role: 'assistant',
          text: 'ok',
          toolCalls: [{ id: '1', name: 'tasks.list', status: 'success', result: '4', data: { tasks: 4 } }],
        },
      ],
    })
    expect(t.tainted).toBe(true)
    expect(t.turns[0]?.at?.toISOString()).toBe('2026-11-21T09:18:00.000Z')
    expect(t.turns[1]?.toolCalls[0]).toMatchObject({ status: 'success', result: '4', data: { tasks: 4 } })
  })

  it('keeps the structured data of a finished call', () => {
    let t = sent(EMPTY, 'search', new Date())
    t = apply(t, ev('tool_call_started', { toolCall: { id: '1', name: 'websearch.search', args: '{}' } }))
    t = apply(
      t,
      ev('tool_call_finished', {
        toolCall: { id: '1', name: 'websearch.search', status: 'success', result: 'none', data: { results: [] } },
      }),
    )
    expect(t.turns[1]?.toolCalls[0]).toMatchObject({ status: 'success', data: { results: [] } })
  })

  it('carries the attachments of a reopened conversation, in order (E17-2)', () => {
    const pdf = { id: 'p', name: 'report.pdf', mediaType: 'application/pdf', size: 1200, kind: 'pdf', available: true }
    const png = { id: 'i', name: 'photo.png', mediaType: 'image/png', size: 300, kind: 'image', available: true }
    const t = fromState({
      id: 'c',
      title: 'report.pdf',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [
        { role: 'user', text: '', attachments: [pdf, png] },
        { role: 'assistant', text: 'Read.' },
        { role: 'user', text: 'and?', attachments: null },
      ],
    })
    expect(t.turns[0]?.attachments).toEqual([pdf, png])
    expect(t.turns[0]?.text).toBe('')
    expect(t.turns[1]?.attachments).toBeUndefined()
    expect(t.turns[2]?.attachments).toBeUndefined()
    expect(t.tainted).toBe(false)
  })

  it('keeps the attachments of a message being sent', () => {
    const png = { id: 'i', name: 'photo.png', mediaType: 'image/png', size: 300, kind: 'image' as const, available: true }
    expect(sent(EMPTY, '', new Date(), [png]).turns[0]?.attachments).toEqual([png])
    expect(sent(EMPTY, 'hi', new Date()).turns[0]?.attachments).toBeUndefined()
  })

  it('shows an attachment of an unknown kind as a plain file', () => {
    const t = fromState({
      id: 'c',
      title: '',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [{ role: 'user', text: '', attachments: [{ id: 'x', name: 'x.3d', mediaType: 'model/3d', size: 1, kind: 'model', available: true }] }],
    })
    expect(t.turns[0]?.attachments?.[0]?.kind).toBe('text')
  })

  it('tells a missing blob, and the page count and duration when known (E17-7)', () => {
    const t = fromState({
      id: 'c',
      title: '',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [
        {
          role: 'user',
          text: '',
          attachments: [
            { id: 'p', name: 'r.pdf', mediaType: 'application/pdf', size: 1, kind: 'pdf', available: false, pages: 12 },
            { id: 'a', name: 't.mp3', mediaType: 'audio/mpeg', size: 1, kind: 'audio', available: true, durationSeconds: 65.5, pages: 0 },
          ],
        },
      ],
    })
    expect(t.turns[0]?.attachments).toEqual([
      { id: 'p', name: 'r.pdf', mediaType: 'application/pdf', size: 1, kind: 'pdf', available: false, pages: 12 },
      { id: 'a', name: 't.mp3', mediaType: 'audio/mpeg', size: 1, kind: 'audio', available: true, durationSeconds: 65.5 },
    ])
  })
})

describe('toAttachment', () => {
  it('keeps the cut sheets of a spreadsheet, and only valid ones (E17-11)', () => {
    const info = { id: 's', name: 's.xlsx', mediaType: 'application/zip', size: 3, kind: 'office', available: true }
    expect(toAttachment({ ...info, sheets: [{ sheet: 'Sales', shown: 1000, total: 5000 }, { sheet: 'Bad', shown: 0, total: 2 }] }).sheets).toEqual([
      { sheet: 'Sales', shown: 1000, total: 5000 },
    ])
    expect(toAttachment({ ...info, sheets: null }).sheets).toBeUndefined()
    expect(toAttachment({ ...info, sheets: [{ sheet: 'Bad', shown: 3, total: -1 }] }).sheets).toBeUndefined()
  })
})
