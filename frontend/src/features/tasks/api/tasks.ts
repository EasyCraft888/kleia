import { Events } from '@wailsio/runtime'
import type { Draft, Patch, Task } from '@/bindings/github.com/easycraft/kleia/internal/modules/todo/models'
import * as TasksService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/tasksservice'

export type { Draft, Patch, Task }

/** Which tasks to list. */
export type TaskStatus = 'open' | 'done' | 'all'

// Direct actions of the user on the task file: no assistant, no validation.
// A refusal rejects with an error code (tasks.not_found, tasks.invalid).

/** The tasks of a status, in the order of the task file. */
export async function listTasks(status: TaskStatus): Promise<Task[]> {
  return (await TasksService.List(status)) ?? []
}

export async function addTask(draft: Draft): Promise<Task> {
  return TasksService.Add(draft)
}

/** Marks a task done, or reopens it. */
export async function setTaskDone(id: string, done: boolean): Promise<Task> {
  return TasksService.SetDone(id, done)
}

export async function updateTask(id: string, patch: Patch): Promise<Task> {
  return TasksService.Update(id, patch)
}

export async function deleteTask(id: string): Promise<void> {
  return TasksService.Delete(id)
}

/**
 * Calls `listener` when the tasks may have changed: the backend signals
 * every write of the task file (by the user or the assistant); a hand edit
 * outside the app is caught when the window gets the focus back.
 */
export function onTasksChanged(listener: () => void): () => void {
  const off = Events.On('tasks:changed', listener)
  window.addEventListener('focus', listener)
  return () => {
    off()
    window.removeEventListener('focus', listener)
  }
}
