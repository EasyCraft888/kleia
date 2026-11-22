import { useCallback, useState, useSyncExternalStore } from 'react'
import { listTasks, onTasksChanged } from '../api/tasks'
import { parseTasks, type TaskItem } from './data'

/** Every task of the task file, as the views share it. */
export type TasksState =
  | { status: 'loading' }
  | { status: 'loaded'; tasks: TaskItem[] }
  | { status: 'failed'; error: unknown }

// One copy of the tasks for every mounted view (side panel, tool blocks of
// the thread): it is fetched when the first view mounts, then again on each
// change signalled by the backend (tasks:changed) or after an action; it is
// dropped when the last view unmounts.
const listeners = new Set<() => void>()
let state: TasksState = { status: 'loading' }
let stop: (() => void) | undefined
let generation = 0

function publish(next: TasksState) {
  state = next
  listeners.forEach((l) => {
    l()
  })
}

/** Fetches the tasks again; a later fetch wins over an earlier one. */
export function refreshTasks(): void {
  const current = ++generation
  listTasks('all')
    .then((data) => {
      if (current === generation) {
        publish({ status: 'loaded', tasks: parseTasks(data) ?? [] })
      }
    })
    .catch((error: unknown) => {
      if (current === generation) {
        publish({ status: 'failed', error })
      }
    })
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  if (listeners.size === 1) {
    stop = onTasksChanged(refreshTasks)
    refreshTasks()
  }
  return () => {
    listeners.delete(listener)
    if (listeners.size === 0) {
      stop?.()
      stop = undefined
      generation++
      state = { status: 'loading' }
    }
  }
}

const snapshot = () => state

/**
 * The live tasks, and `act` to run an action of the user on them: the tasks
 * are fetched again once it is done, its error is kept to be shown; it
 * resolves to whether the action succeeded.
 */
export function useTasks(): { tasks: TasksState; error: unknown; act: (action: () => Promise<unknown>) => Promise<boolean> } {
  const tasks = useSyncExternalStore(subscribe, snapshot)
  const [error, setError] = useState<unknown>(undefined)
  const act = useCallback(async (action: () => Promise<unknown>) => {
    setError(undefined)
    try {
      await action()
      return true
    } catch (e: unknown) {
      setError(e)
      return false
    } finally {
      refreshTasks()
    }
  }, [])
  return { tasks, error, act }
}
