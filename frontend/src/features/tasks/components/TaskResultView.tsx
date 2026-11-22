import { Trash2 } from 'lucide-react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { deleteTask, setTaskDone } from '../api/tasks'
import { isoDay, type TaskItem } from '../model/data'
import { useTasks } from '../model/useTasks'
import { TaskList } from './TaskList'

/** A compact line for a task that no longer exists. */
export function DeletedTask({ title }: { title?: string }) {
  const { t } = useTranslation()
  return (
    <p className="flex items-center gap-2 px-3 py-1.5 text-muted-foreground [&_svg]:size-3.5">
      <Trash2 aria-hidden />
      {title !== undefined && <span className="min-w-0 truncate line-through">{title}</span>}
      <span>{t('tasks.deleted')}</span>
    </p>
  )
}

/**
 * The tasks of a tool call, in the thread, with their live state: ticking
 * one here, in the side panel or by a later action of the assistant shows
 * at once. Until the tasks are loaded, the state of the call is shown.
 */
export function TaskResultView({ tasks: called }: { tasks: readonly TaskItem[] }) {
  const { t } = useTranslation()
  const { tasks, error, act } = useTasks()
  const live = tasks.status === 'loaded' ? new Map(tasks.tasks.map((task) => [task.id, task])) : undefined
  const shown: TaskItem[] = []
  const deleted: TaskItem[] = []
  for (const task of called) {
    const now = live === undefined ? task : live.get(task.id)
    if (now === undefined) {
      deleted.push(task)
    } else {
      shown.push(now)
    }
  }
  if (called.length === 0) {
    return <p className="px-3 py-2 text-muted-foreground">{t('tasks.none')}</p>
  }
  return (
    <div>
      {shown.length > 0 && (
        <TaskList
          tasks={shown}
          today={isoDay(new Date())}
          onToggle={(task, done) => {
            void act(() => setTaskDone(task.id, done))
          }}
          onDelete={(task) => {
            void act(() => deleteTask(task.id))
          }}
        />
      )}
      {deleted.map((task) => (
        <DeletedTask key={task.id} title={task.title} />
      ))}
      {error !== undefined && (
        <p className="px-3 pb-2 text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
    </div>
  )
}
