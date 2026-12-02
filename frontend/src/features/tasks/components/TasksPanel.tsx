import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Switch } from '@/shared/ui/switch'
import { addTask, deleteTask, setTaskDone } from '../api/tasks'
import { isoDay } from '../model/data'
import { useTasks } from '../model/useTasks'
import { QuickAdd } from './QuickAdd'
import { TaskList } from './TaskList'

/**
 * Content of the side panel for the tasks: quick add, the open tasks (the
 * done ones on demand), live with every change of the task file.
 */
export function TasksPanel() {
  const { t } = useTranslation()
  const { tasks, error, act } = useTasks()
  const [showDone, setShowDone] = useState(false)
  const today = isoDay(new Date())
  let body
  switch (tasks.status) {
    case 'loading':
      body = <p className="px-3 py-2 text-muted-foreground">{t('tasks.loading')}</p>
      break
    case 'failed':
      body = (
        <p className="px-3 py-2 text-primary">
          <ErrorMessage error={tasks.error} />
        </p>
      )
      break
    case 'loaded': {
      const shown = showDone ? tasks.tasks : tasks.tasks.filter((task) => !task.done)
      body =
        shown.length === 0 ? (
          <p className="px-3 py-2 text-muted-foreground">{t(showDone ? 'tasks.none' : 'tasks.noneOpen')}</p>
        ) : (
          <TaskList
            tasks={shown}
            today={today}
            onToggle={(task, done) => {
              void act(() => setTaskDone(task.id, done))
            }}
            onDelete={(task) => {
              void act(() => deleteTask(task.id))
            }}
          />
        )
    }
  }
  return (
    <div className="flex flex-col">
      <QuickAdd onAdd={(draft) => act(() => addTask(draft))} />
      <label className="flex items-center justify-end gap-2 px-3 pt-2 text-[12px] text-muted-foreground">
        {t('tasks.showDone')}
        <Switch checked={showDone} onCheckedChange={setShowDone} />
      </label>
      {error !== undefined && (
        <p className="px-3 pt-2 text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      {body}
    </div>
  )
}
