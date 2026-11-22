import { describe, expect, it } from 'vitest'
import { dayDate, dueState, isoDay, parseResult, parseTask, parseTasks } from './data'

describe('task data', () => {
  it('reads a task and defaults what is missing', () => {
    expect(parseTask({ id: 't1', title: 'Call', done: true, due: '2026-11-30', priority: 'high' })).toEqual({
      id: 't1',
      title: 'Call',
      done: true,
      due: '2026-11-30',
      priority: 'high',
    })
    expect(parseTask({ id: 't1', title: 'Call', due: '', priority: 'urgent' })).toEqual({
      id: 't1',
      title: 'Call',
      done: false,
      priority: 'normal',
    })
    expect(parseTask({ id: 1, title: 'Call' })).toBeUndefined()
    expect(parseTask('t1')).toBeUndefined()
  })

  it('refuses a list with an item that is not a task', () => {
    expect(parseTasks([{ id: 't1', title: 'a' }])).toHaveLength(1)
    expect(parseTasks([{ id: 't1', title: 'a' }, {}])).toBeUndefined()
    expect(parseTasks({})).toBeUndefined()
  })

  it('reads the result of each tool', () => {
    const task = { id: 't1', title: 'a', done: false, priority: 'normal' }
    expect(parseResult('tasks.list', { tasks: [task] })).toEqual({ kind: 'tasks', tasks: [task] })
    expect(parseResult('tasks.list', { tasks: 'x' })).toBeUndefined()
    expect(parseResult('tasks.complete', task)).toEqual({ kind: 'tasks', tasks: [task] })
    expect(parseResult('tasks.add', { id: 't1' })).toBeUndefined()
    expect(parseResult('tasks.delete', { id: 't1' })).toEqual({ kind: 'deleted', id: 't1' })
    expect(parseResult('tasks.delete', { id: 1 })).toBeUndefined()
    expect(parseResult('tasks.list', [task])).toBeUndefined()
  })

  it('compares a due date with today', () => {
    expect(dueState('2026-11-20', '2026-11-21')).toBe('overdue')
    expect(dueState('2026-11-21', '2026-11-21')).toBe('today')
    expect(dueState('2026-12-01', '2026-11-21')).toBe('later')
  })

  it('converts local days', () => {
    expect(isoDay(new Date(2026, 0, 5, 23, 59))).toBe('2026-01-05')
    expect(isoDay(dayDate('2026-11-30'))).toBe('2026-11-30')
  })
})
