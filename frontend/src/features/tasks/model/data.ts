// Tasks as the views show them, and the structured results of the tasks
// tools (Output.Data), checked at the boundary.

export type Priority = 'low' | 'normal' | 'high'

/** A task of the task file. */
export interface TaskItem {
  id: string
  title: string
  done: boolean
  /** YYYY-MM-DD, or undefined when the task has none. */
  due?: string
  priority: Priority
  /** The project the task is attached to, "" for none (the views only). */
  project?: string
}

/** The data of a tasks tool: the tasks of the call, or a deleted id. */
export type TaskResult = { kind: 'tasks'; tasks: TaskItem[] } | { kind: 'deleted'; id: string }

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isPriority(value: unknown): value is Priority {
  return value === 'low' || value === 'normal' || value === 'high'
}

/** A task read from the backend; undefined when it is not one. */
export function parseTask(value: unknown): TaskItem | undefined {
  if (!isRecord(value) || typeof value['id'] !== 'string' || typeof value['title'] !== 'string') {
    return undefined
  }
  const task: TaskItem = {
    id: value['id'],
    title: value['title'],
    done: value['done'] === true,
    priority: isPriority(value['priority']) ? value['priority'] : 'normal',
  }
  if (typeof value['due'] === 'string' && value['due'] !== '') {
    task.due = value['due']
  }
  if (typeof value['project'] === 'string' && value['project'] !== '') {
    task.project = value['project']
  }
  return task
}

/** A list of tasks; undefined when one item is not a task. */
export function parseTasks(value: unknown): TaskItem[] | undefined {
  if (!Array.isArray(value)) {
    return undefined
  }
  const tasks = value.map(parseTask)
  return tasks.every((t) => t !== undefined) ? tasks : undefined
}

/**
 * The result of a tasks tool: {tasks: [...]} for tasks.list, a task for
 * tasks.add, tasks.update and tasks.complete, {id} for tasks.delete.
 */
export function parseResult(name: string, data: unknown): TaskResult | undefined {
  if (!isRecord(data)) {
    return undefined
  }
  if (name === 'tasks.delete') {
    return typeof data['id'] === 'string' ? { kind: 'deleted', id: data['id'] } : undefined
  }
  if (name === 'tasks.list') {
    const tasks = parseTasks(data['tasks'])
    return tasks === undefined ? undefined : { kind: 'tasks', tasks }
  }
  const task = parseTask(data)
  return task === undefined ? undefined : { kind: 'tasks', tasks: [task] }
}

/** The local date of a day, YYYY-MM-DD. */
export function isoDay(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${String(date.getFullYear())}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

/** How a due date compares to today (both YYYY-MM-DD). */
export function dueState(due: string, today: string): 'overdue' | 'today' | 'later' {
  if (due < today) {
    return 'overdue'
  }
  return due === today ? 'today' : 'later'
}

/** The local Date of a YYYY-MM-DD day, for formatting. */
export function dayDate(day: string): Date {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(y ?? 1970, (m ?? 1) - 1, d ?? 1)
}
