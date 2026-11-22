import type { ReactNode } from 'react'
import { parseResult } from '../model/data'
import { DeletedTask, TaskResultView } from './TaskResultView'

const TOOLS = ['tasks.add', 'tasks.list', 'tasks.update', 'tasks.complete', 'tasks.delete'] as const

/**
 * Views of the tasks tools' results, by tool name, for the tool blocks of
 * the chat. A view returns null when the data is not what it expects: the
 * block then shows the text result.
 */
export function taskResultViews(): Record<string, (data: unknown) => ReactNode> {
  return Object.fromEntries(
    TOOLS.map((name) => [
      name,
      (data: unknown) => {
        const result = parseResult(name, data)
        if (result === undefined) {
          return null
        }
        return result.kind === 'deleted' ? <DeletedTask /> : <TaskResultView tasks={result.tasks} />
      },
    ]),
  )
}
