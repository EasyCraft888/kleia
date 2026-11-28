import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import {
  ALL_PROJECTS,
  admits,
  currentFilter,
  ProjectFilterSelect,
  showsProjectFilter,
  useProjectChoices,
} from '@/shared/projects'
import { Switch } from '@/shared/ui/switch'
import { listProjectChoices, moveTaskToProject, onProjectsChanged } from '../api/projects'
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
  const [filter, setFilter] = useState(ALL_PROJECTS)
  const { projects, error: projectsError } = useProjectChoices(listProjectChoices, onProjectsChanged)
  const shownFilter = currentFilter(filter, projects)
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
      const shown = tasks.tasks.filter(
        (task) => (showDone || !task.done) && admits(shownFilter, task.project ?? '', projects),
      )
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
            projects={projects}
            onMove={(task, project) => {
              void act(() => moveTaskToProject(task.id, project))
            }}
          />
        )
    }
  }
  return (
    <div className="flex flex-col">
      <QuickAdd onAdd={(draft) => act(() => addTask(draft))} />
      <div className="flex items-center justify-end gap-3 px-3 pt-2">
        {showsProjectFilter(shownFilter, projects) && (
          <ProjectFilterSelect projects={projects} value={shownFilter} onChange={setFilter} />
        )}
        <label className="flex items-center gap-2 text-[12px] text-muted-foreground">
          {t('tasks.showDone')}
          <Switch checked={showDone} onCheckedChange={setShowDone} />
        </label>
      </div>
      {projectsError !== undefined && (
        <p className="px-3 pt-2 text-primary">
          <ErrorMessage error={projectsError} />
        </p>
      )}
      {error !== undefined && (
        <p className="px-3 pt-2 text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      {body}
    </div>
  )
}
