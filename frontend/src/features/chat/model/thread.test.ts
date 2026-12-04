import { describe, expect, it } from 'vitest'
import {
  apply,
  delegateModel,
  edited,
  EMPTY,
  fromState,
  keepError,
  progress,
  reopenedDelegate,
  resumed,
  sent,
  toAttachment,
  toolStatus,
  waitedNames,
  type ToolCall,
} from './thread'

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
    expect(progress(t)).toMatchObject({ step: 1, running: { id: '1', name: 'email.send' }, writing: false })
    t = apply(
      t,
      ev('approval_requested', { approval: { id: 'a', tool: 'email.send', callId: '1', chain: ['agent:agent'] } }),
    )
    expect(t.turns[1]?.toolCalls[0]).toMatchObject({ status: 'awaiting', args: { to: 'a' } })
    t = apply(t, ev('approval_resolved', { approval: { id: 'a', verdict: 'rejected' } }))
    t = apply(
      t,
      ev('tool_call_finished', { toolCall: { id: '1', name: 'email.send', status: 'rejected', durationMs: 400 } }),
    )
    expect(t.turns[1]?.toolCalls[0]).toMatchObject({ status: 'refused', durationMs: 400 })
    t = apply(t, ev('text', { text: 'Not sent.' }))
    expect(progress(t)).toEqual({ step: 2, writing: true })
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
        { index: 0, role: 'user', text: 'hi', at: '2026-11-21T09:18:00Z' },
        {
          index: 1,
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

  it('loads the title and the answers a fork can start from (ADR 0091)', () => {
    const t = fromState({
      id: 'c',
      title: 'Trip',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [
        { index: 0, role: 'user', text: 'Plan a trip' },
        { index: 1, role: 'assistant', text: 'Lisbon.', forkable: true },
        { index: 2, role: 'user', text: 'Book it' },
        { index: 3, role: 'assistant', text: 'Let me look.' },
      ],
    })
    expect(t.title).toBe('Trip')
    expect(t.turns.map((turn) => turn.forkable)).toEqual([undefined, true, undefined, undefined])
  })

  it('loads the failure of a turn, and resumes the last one (ADR 0089)', () => {
    // The code arrives as the bindings' Code: any string of the catalogue.
    const failed: object = { failure: { code: 'agent.turn_limit', params: { max: '20' } } }
    const t = fromState({
      id: 'c',
      title: 'x',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [
        { index: 0, role: 'user', text: 'hi' },
        { index: 1, role: 'assistant', text: '', ...failed },
      ],
    })
    expect(t.turns[1]?.failure).toEqual({ code: 'agent.turn_limit', params: { max: '20' } })
    const again = resumed({ ...t, error: { code: 'model.failed', params: {} } })
    expect(again.running).toBe(true)
    expect(again.error).toBeUndefined()
    expect(again.turns[1]?.failure).toBeUndefined()
    expect(again.turns[0]).toBe(t.turns[0])
    // Nothing failed last: only the run starts.
    expect(resumed(EMPTY)).toMatchObject({ turns: [], running: true })
  })

  it('carries the stored position of each turn, and cuts the thread at an edited one (ADR 0090)', () => {
    const attachment = { id: 'a', name: 'notes.md', mediaType: 'text/markdown', size: 3, kind: 'text', available: true }
    const t = fromState({
      id: 'c',
      title: 'x',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [
        { role: 'user', text: 'List my files', index: 0 },
        { role: 'assistant', text: 'Two.', index: 1 },
        { role: 'user', text: 'Read this', index: 4, attachments: [attachment] },
        { role: 'assistant', text: 'Done.', index: 5 },
      ],
    })
    expect(t.turns.map((turn) => turn.index)).toEqual([0, 1, 4, 5])
    const at = new Date('2026-12-03T10:00:00Z')
    const again = edited(
      { ...t, error: { code: 'model.failed', params: {} }, notices: [{ code: 'n', params: {} }] },
      2,
      'Read it',
      at,
    )
    expect(again.running).toBe(true)
    expect(again.error).toBeUndefined()
    expect(again.notices).toEqual([])
    expect(again.turns).toHaveLength(4)
    expect(again.turns.slice(0, 2)).toEqual(t.turns.slice(0, 2))
    expect(again.turns[2]).toMatchObject({ role: 'user', text: 'Read it', at, index: 4 })
    expect(again.turns[2]?.attachments).toEqual(t.turns[2]?.attachments)
    expect(again.turns[3]).toEqual({ role: 'assistant', text: '', toolCalls: [], parts: [] })
    // No such turn: nothing changes.
    expect(edited(t, 9, 'x', at)).toBe(t)
  })

  it('keeps the live error over a reload unless the last turn saved the same one', () => {
    const failed = (code: string, params: Record<string, string> = {}) => ({
      ...EMPTY,
      turns: [
        { role: 'user' as const, text: 'hi', toolCalls: [], parts: [] },
        { role: 'assistant' as const, text: '', toolCalls: [], parts: [], failure: { code, params } },
      ],
    })
    const live = { ...EMPTY, error: { code: 'model.failed', params: { status: '529' } } }
    // Saved on the last turn: shown there, not twice.
    expect(keepError(live, failed('model.failed', { status: '529' }))).toEqual({})
    // An edit refused on a conversation whose last turn failed otherwise stays.
    expect(keepError(live, failed('model.timeout'))).toEqual({ error: live.error })
    expect(keepError(live, failed('model.failed', { status: '500' }))).toEqual({ error: live.error })
    expect(keepError(live, EMPTY)).toEqual({ error: live.error })
    const notice = { code: 'attachment.images_omitted', params: {} }
    expect(keepError({ ...EMPTY, notices: [notice] }, EMPTY)).toEqual({ notices: [notice] })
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
        { index: 0, role: 'user', text: '', attachments: [pdf, png] },
        { index: 1, role: 'assistant', text: 'Read.' },
        { index: 2, role: 'user', text: 'and?', attachments: null },
      ],
    })
    expect(t.turns[0]?.attachments).toEqual([pdf, png])
    expect(t.turns[0]?.text).toBe('')
    expect(t.turns[1]?.attachments).toBeUndefined()
    expect(t.turns[2]?.attachments).toBeUndefined()
    expect(t.tainted).toBe(false)
  })

  it('keeps the attachments of a message being sent', () => {
    const png = {
      id: 'i',
      name: 'photo.png',
      mediaType: 'image/png',
      size: 300,
      kind: 'image' as const,
      available: true,
    }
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
      messages: [
        {
          index: 0,
          role: 'user',
          text: '',
          attachments: [{ id: 'x', name: 'x.3d', mediaType: 'model/3d', size: 1, kind: 'model', available: true }],
        },
      ],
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
          index: 0,
          role: 'user',
          text: '',
          attachments: [
            { id: 'p', name: 'r.pdf', mediaType: 'application/pdf', size: 1, kind: 'pdf', available: false, pages: 12 },
            {
              id: 'a',
              name: 't.mp3',
              mediaType: 'audio/mpeg',
              size: 1,
              kind: 'audio',
              available: true,
              durationSeconds: 65.5,
              pages: 0,
            },
          ],
        },
      ],
    })
    expect(t.turns[0]?.attachments).toEqual([
      { id: 'p', name: 'r.pdf', mediaType: 'application/pdf', size: 1, kind: 'pdf', available: false, pages: 12 },
      {
        id: 'a',
        name: 't.mp3',
        mediaType: 'audio/mpeg',
        size: 1,
        kind: 'audio',
        available: true,
        durationSeconds: 65.5,
      },
    ])
  })
})

describe('toAttachment', () => {
  it('keeps the cut sheets of a spreadsheet, and only valid ones (E17-11)', () => {
    const info = { id: 's', name: 's.xlsx', mediaType: 'application/zip', size: 3, kind: 'office', available: true }
    expect(
      toAttachment({
        ...info,
        sheets: [
          { sheet: 'Sales', shown: 1000, total: 5000 },
          { sheet: 'Bad', shown: 0, total: 2 },
        ],
      }).sheets,
    ).toEqual([{ sheet: 'Sales', shown: 1000, total: 5000 }])
    expect(toAttachment({ ...info, sheets: null }).sheets).toBeUndefined()
    expect(toAttachment({ ...info, sheets: [{ sheet: 'Bad', shown: 3, total: -1 }] }).sheets).toBeUndefined()
  })

  describe('sub-agents (E37-3)', () => {
    const delegated = (...names: string[]) => {
      let t = sent(EMPTY, 'go', new Date())
      for (const name of names) {
        t = apply(t, ev('tool_call_started', { toolCall: { id: `d-${name}`, name: 'core.delegate', args: { name } } }))
        t = apply(
          t,
          ev('tool_call_finished', {
            toolCall: { id: `d-${name}`, name: 'core.delegate', status: 'success', data: { name, state: 'running' } },
          }),
        )
      }
      return t
    }
    const call = (t: ReturnType<typeof delegated>, id: string) =>
      t.turns.flatMap((x) => x.toolCalls).find((c) => c.id === id)

    it('keeps a delegate block running, then applies its end in any turn, after the answer finished', () => {
      let t = delegated('minutes')
      expect(call(t, 'd-minutes')).toMatchObject({ status: 'running', outcome: 'success' })
      t = apply(t, ev('finished', {}))
      t = sent(t, 'next', new Date())
      t = apply(
        t,
        ev('subagent_ended', {
          subAgent: {
            callId: 'd-minutes',
            name: 'minutes',
            status: 'success',
            result: 'Approved.',
            untrusted: false,
            usage: [{ inputTokens: 1, outputTokens: 2, cost: 0.1, priced: true, local: false, skillTokens: 0 }],
          },
        }),
      )
      expect(call(t, 'd-minutes')).toMatchObject({ status: 'success', result: 'Approved.' })
      expect(t.turns[1]?.usage).toEqual([
        { inputTokens: 1, outputTokens: 2, cost: 0.1, priced: true, local: false, skillTokens: 0, callId: 'd-minutes' },
      ])
      expect(
        apply(
          t,
          ev('subagent_ended', { subAgent: { callId: 'nope', name: 'x', status: 'success', untrusted: false } }),
        ),
      ).toEqual(t)
    })

    it('reads a stop from its code and a failure from its status', () => {
      let t = delegated('a', 'b', 'c')
      t = apply(
        t,
        ev('subagent_ended', {
          subAgent: {
            callId: 'd-a',
            name: 'a',
            status: 'cancelled',
            untrusted: false,
            error: { code: 'subagent.stopped' },
          },
        }),
      )
      t = apply(
        t,
        ev('subagent_ended', {
          subAgent: { callId: 'd-b', name: 'b', status: 'failed', untrusted: false, error: { code: 'model.failed' } },
        }),
      )
      t = apply(
        t,
        ev('subagent_ended', {
          subAgent: { callId: 'd-c', name: 'c', status: 'timeout', untrusted: false, error: { code: 'tool.timeout' } },
        }),
      )
      expect(call(t, 'd-a')).toMatchObject({ status: 'stopped', error: { code: 'subagent.stopped' } })
      expect(call(t, 'd-b')).toMatchObject({ status: 'error', error: { code: 'model.failed' } })
      expect(call(t, 'd-c')).toMatchObject({ status: 'error', error: { code: 'tool.timeout' } })
    })

    it('attaches each confirmation to its delegate block by call id and restores the prior status by approval id', () => {
      let t = delegated('minutes', 'summary')
      const asks = (name: string) =>
        ev('approval_requested', {
          approval: {
            id: `a-${name}`,
            tool: 'notes.create',
            callId: `d-${name}`,
            chain: ['agent:agent', `subagent:${name}`],
          },
        })
      t = apply(apply(t, asks('summary')), asks('minutes'))
      expect(call(t, 'd-minutes')).toMatchObject({
        status: 'awaiting',
        approval: { id: 'a-minutes', prior: 'running' },
      })
      expect(call(t, 'd-summary')?.status).toBe('awaiting')
      // A sub-agent's request leaves the delegate block's name as is.
      expect(call(t, 'd-summary')?.chain).toBeUndefined()
      t = apply(t, ev('approval_resolved', { approval: { id: 'a-summary', verdict: 'approved' } }))
      expect(call(t, 'd-summary')?.status).toBe('running')
      expect(call(t, 'd-summary')?.approval).toBeUndefined()
      expect(call(t, 'd-minutes')?.status).toBe('awaiting')
      // Unknown ids change nothing.
      expect(apply(t, ev('approval_resolved', { approval: { id: 'nope', verdict: 'approved' } }))).toEqual(t)
      expect(
        apply(t, ev('approval_requested', { approval: { id: 'x', tool: 'notes.create', callId: 'nope' } })),
      ).toEqual(t)
      expect(apply(t, ev('approval_requested', { approval: { id: 'x', tool: 'notes.create' } }))).toEqual(t)
    })

    it('reopens a delegate block in the state of its late data', () => {
      const block = (data: unknown): ToolCall => ({ id: 'd', name: 'core.delegate', args: {}, status: 'success', data })
      expect(reopenedDelegate(block({ name: 'r', state: 'done' }), false)).toMatchObject({ status: 'success' })
      expect(reopenedDelegate(block({ name: 'r', state: 'failed', code: 'agent.turn_limit' }), false)).toMatchObject({
        status: 'error',
        error: { code: 'agent.turn_limit' },
      })
      expect(
        reopenedDelegate(block({ name: 'r', state: 'stopped', code: 'subagent.stopped_answer_ended' }), false),
      ).toMatchObject({ status: 'stopped', error: { code: 'subagent.stopped_answer_ended' } })
      // A lifetime's end shows as live: an error, not a stop.
      expect(reopenedDelegate(block({ name: 'r', state: 'stopped', code: 'tool.timeout' }), false)).toMatchObject({
        status: 'error',
        error: { code: 'tool.timeout' },
      })
      expect(reopenedDelegate(block({ name: 'r', state: 'running' }), true).status).toBe('running')
      expect(reopenedDelegate(block({ name: 'r', state: 'running' }), false).status).toBe('stopped')
      expect(reopenedDelegate(block('garbage'), false).status).toBe('success')
      const refused: ToolCall = { ...block({ state: 'stopped' }), status: 'error' }
      expect(reopenedDelegate(refused, false)).toBe(refused)
      const t = fromState({
        id: 'c',
        title: 'x',
        tainted: false,
        running: false,
        currency: 'EUR',
        messages: [
          {
            index: 0,
            role: 'assistant',
            text: '',
            toolCalls: [
              {
                id: 'd',
                name: 'core.delegate',
                args: { name: 'r' },
                status: 'success',
                result: 'sub-agent r started',
                data: { name: 'r', state: 'stopped', code: 'subagent.stopped_answer_ended' },
              },
            ],
          },
        ],
      })
      expect(t.turns[0]?.toolCalls[0]).toMatchObject({
        status: 'stopped',
        error: { code: 'subagent.stopped_answer_ended' },
      })
    })

    it('keeps the end of a sub-agent that arrives before its delegate call finished', () => {
      let t = sent(EMPTY, 'go', new Date())
      t = apply(t, ev('tool_call_started', { toolCall: { id: 'd', name: 'core.delegate', args: { name: 'r' } } }))
      t = apply(
        t,
        ev('subagent_ended', {
          subAgent: { callId: 'd', name: 'r', status: 'success', result: 'Done.', untrusted: false },
        }),
      )
      t = apply(
        t,
        ev('tool_call_finished', {
          toolCall: {
            id: 'd',
            name: 'core.delegate',
            status: 'success',
            result: 'sub-agent r started',
            durationMs: 5,
            data: { name: 'r', state: 'running' },
          },
        }),
      )
      expect(call(t, 'd')).toMatchObject({ status: 'success', result: 'Done.', outcome: 'success', durationMs: 5 })
      // A stop that came first stays a stop.
      t = sent(t, 'again', new Date())
      t = apply(t, ev('tool_call_started', { toolCall: { id: 'e', name: 'core.delegate', args: { name: 's' } } }))
      t = apply(
        t,
        ev('subagent_ended', {
          subAgent: {
            callId: 'e',
            name: 's',
            status: 'cancelled',
            untrusted: false,
            error: { code: 'subagent.stopped_answer_ended' },
          },
        }),
      )
      t = apply(
        t,
        ev('tool_call_finished', {
          toolCall: {
            id: 'e',
            name: 'core.delegate',
            status: 'success',
            result: 'sub-agent s started',
            data: { name: 's', state: 'running' },
          },
        }),
      )
      expect(call(t, 'e')).toMatchObject({ status: 'stopped', error: { code: 'subagent.stopped_answer_ended' } })
    })

    it('keeps a confirmation that arrives before its delegate call finished', () => {
      let t = sent(EMPTY, 'go', new Date())
      t = apply(t, ev('tool_call_started', { toolCall: { id: 'd', name: 'core.delegate', args: { name: 'r' } } }))
      t = apply(t, ev('approval_requested', { approval: { id: 'a', tool: 'notes.create', callId: 'd' } }))
      t = apply(
        t,
        ev('tool_call_finished', {
          toolCall: {
            id: 'd',
            name: 'core.delegate',
            status: 'success',
            result: 'sub-agent r started',
            data: { name: 'r', state: 'running' },
          },
        }),
      )
      expect(call(t, 'd')).toMatchObject({
        status: 'awaiting',
        approval: { id: 'a', prior: 'running' },
        result: 'sub-agent r started',
        data: { name: 'r', state: 'running' },
      })
      t = apply(t, ev('approval_resolved', { approval: { id: 'a', verdict: 'approved' } }))
      expect(call(t, 'd')?.status).toBe('running')
    })

    it('follows the steps of a sub-agent by its delegate call in any turn, until its end (E37-4)', () => {
      let t = delegated('research')
      t = sent(apply(t, ev('finished', {})), 'next', new Date())
      t = apply(t, ev('subagent_step', { step: { callId: 'd-research', name: 'research', tool: 'notes.read' } }))
      expect(call(t, 'd-research')?.step).toBe('notes.read')
      t = apply(t, ev('subagent_step', { step: { callId: 'd-research', name: 'research' } }))
      expect(call(t, 'd-research')?.step).toBe('')
      expect(apply(t, ev('subagent_step', { step: { callId: 'nope', name: 'x', tool: 'a' } }))).toEqual(t)
      expect(apply(t, ev('subagent_step', {}))).toEqual(t)
      t = apply(t, ev('subagent_step', { step: { callId: 'd-research', name: 'research', tool: 'web.search' } }))
      t = apply(
        t,
        ev('subagent_ended', {
          subAgent: {
            callId: 'd-research',
            name: 'research',
            status: 'cancelled',
            untrusted: false,
            error: { code: 'subagent.cancelled_by_user' },
          },
        }),
      )
      expect(call(t, 'd-research')).toMatchObject({ status: 'stopped', error: { code: 'subagent.cancelled_by_user' } })
      expect(call(t, 'd-research')?.step).toBeUndefined()
    })

    it('reopens a delegate block with no step, and with no model when saved before E37-4', () => {
      const t = fromState({
        id: 'c',
        title: 'x',
        tainted: false,
        running: true,
        currency: 'EUR',
        messages: [
          {
            index: 0,
            role: 'assistant',
            text: '',
            toolCalls: [
              {
                id: 'old',
                name: 'core.delegate',
                args: { name: 'a' },
                status: 'success',
                data: { name: 'a', state: 'running' },
              },
              {
                id: 'new',
                name: 'core.delegate',
                args: { name: 'b' },
                status: 'success',
                data: { name: 'b', state: 'running', model: 'openai/gpt' },
              },
            ],
          },
        ],
      })
      const [old, recent] = t.turns[0]?.toolCalls ?? []
      expect(old?.step).toBeUndefined()
      expect(recent?.step).toBeUndefined()
      expect(old === undefined ? 'missing' : delegateModel(old)).toBeUndefined()
      expect(recent === undefined ? undefined : delegateModel(recent)).toBe('openai/gpt')
      expect(
        delegateModel({ id: 'x', name: 'core.delegate', args: {}, status: 'running', data: 'garbage' }),
      ).toBeUndefined()
    })

    it('names the sub-agents a wait waits for', () => {
      const wait = (args: unknown, data?: unknown): ToolCall => ({
        id: 'w',
        name: 'core.subagent_wait',
        args,
        status: 'success',
        ...(data === undefined ? {} : { data }),
      })
      expect(waitedNames(wait({ names: ['minutes', 'budget'] }))).toEqual(['minutes', 'budget'])
      expect(waitedNames(wait({}, { subagents: [{ name: 'a' }, { name: 'b' }, 3] }))).toEqual(['a', 'b'])
      expect(waitedNames(wait({ names: [] }))).toEqual([])
      expect(waitedNames(wait(null, 'garbage'))).toEqual([])
    })
  })
})

describe('the parts of an answer (F1-8)', () => {
  it('interleaves the streamed text and the calls in the order they happened', () => {
    let t = sent(EMPTY, 'send it', new Date())
    t = apply(t, ev('text', { text: 'Let me ' }))
    t = apply(t, ev('text', { text: 'look.' }))
    t = apply(
      t,
      ev('tool_call_started', {
        toolCall: { id: '1', name: 'email.send', args: '{"subject":"Q3"}', known: true, object: 'Q3' },
      }),
    )
    t = apply(t, ev('tool_call_finished', { toolCall: { id: '1', name: 'email.send', status: 'success' } }))
    t = apply(t, ev('text', { text: 'Sent.' }))
    const answer = t.turns[1]
    expect(answer?.parts).toEqual([
      { kind: 'text', text: 'Let me look.' },
      { kind: 'tool', id: '1' },
      { kind: 'text', text: 'Sent.' },
    ])
    // The whole text reads as the reopened answer does.
    expect(answer?.text).toBe('Let me look.\n\nSent.')
    expect(answer?.toolCalls[0]).toMatchObject({ known: true, object: 'Q3', status: 'success' })
    expect(t.turns[0]?.parts).toEqual([])
  })

  it('tells nothing of a call the backend did not describe', () => {
    let t = sent(EMPTY, 'search', new Date())
    t = apply(t, ev('tool_call_started', { toolCall: { id: '1', name: 'github.search', args: '{}', object: '' } }))
    t = apply(t, ev('text', { text: '' }))
    const call = t.turns[1]?.toolCalls[0]
    expect(call?.known).toBeUndefined()
    expect(call?.object).toBeUndefined()
    expect(t.turns[1]?.parts).toEqual([{ kind: 'tool', id: '1' }])
  })

  it('reopens an answer in the order it was saved', () => {
    const t = fromState({
      id: 'c',
      title: 'x',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [
        { role: 'user', text: 'Send it', index: 0, parts: [] },
        {
          role: 'assistant',
          text: 'Looking.\n\nSent.',
          index: 1,
          toolCalls: [
            { id: '1', name: 'email.send', status: 'success', known: true, object: 'Q3' },
            { id: '2', name: 'github.search', status: 'success' },
          ],
          parts: [
            { kind: 'text', text: 'Looking.' },
            { kind: 'tool', callId: '1' },
            { kind: 'tool', callId: '2' },
            // A call it does not hold, and an unknown kind, are left out.
            { kind: 'tool', callId: '9' },
            { kind: 'image' },
            { kind: 'text', text: 'Sent.' },
          ],
        },
      ],
    })
    expect(t.turns[0]?.parts).toEqual([])
    expect(t.turns[1]?.parts).toEqual([
      { kind: 'text', text: 'Looking.' },
      { kind: 'tool', id: '1' },
      { kind: 'tool', id: '2' },
      { kind: 'text', text: 'Sent.' },
    ])
    expect(t.turns[1]?.toolCalls[0]).toMatchObject({ known: true, object: 'Q3' })
    expect(t.turns[1]?.toolCalls[1]?.known).toBeUndefined()
  })

  it('reopens an answer saved without its parts as its calls, then its text', () => {
    const t = fromState({
      id: 'c',
      title: 'x',
      tainted: false,
      running: false,
      currency: 'EUR',
      messages: [
        { role: 'assistant', text: 'Done.', index: 0, toolCalls: [{ id: '1', name: 'tasks.list', status: 'success' }] },
        { role: 'assistant', text: '', index: 1, toolCalls: [{ id: '2', name: 'tasks.list', status: 'success' }] },
      ],
    })
    expect(t.turns[0]?.parts).toEqual([
      { kind: 'tool', id: '1' },
      { kind: 'text', text: 'Done.' },
    ])
    expect(t.turns[1]?.parts).toEqual([{ kind: 'tool', id: '2' }])
  })
})

describe('the notices of the thread (F1-8)', () => {
  const notice = (code: string, model: string) => ev('notice', { notice: { code, params: { model } } })

  it('keeps one notice per code, the latest, until the next message', () => {
    let t = sent(EMPTY, 'hi', new Date())
    t = apply(t, notice('attachment.images_omitted', 'a'))
    t = apply(t, notice('agent.tools_unavailable', 'a'))
    t = apply(t, notice('agent.tools_unavailable', 'b'))
    t = apply(t, ev('notice'))
    expect(t.notices).toEqual([
      { code: 'attachment.images_omitted', params: { model: 'a' } },
      { code: 'agent.tools_unavailable', params: { model: 'b' } },
    ])
    t = apply(t, ev('finished', { error: { code: 'model.failed', params: {} } }))
    expect(t.notices).toHaveLength(2)
    expect(sent(t, 'again', new Date()).notices).toEqual([])
  })
})
