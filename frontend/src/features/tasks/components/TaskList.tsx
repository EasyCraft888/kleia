import { Trash2 } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatDate } from '@/shared/lib/format'
import { MoveToProjectSelect, type ProjectChoice } from '@/shared/projects'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Checkbox } from '@/shared/ui/checkbox'
import { dayDate, dueState, type TaskItem } from '../model/data'

export interface TaskListProps {
  tasks: readonly TaskItem[]
  /** Today, YYYY-MM-DD: an earlier due date of an open task is overdue. */
  today: string
  onToggle: (task: TaskItem, done: boolean) => void
  onDelete: (task: TaskItem) => void
  /** The user's projects: with any, each task can be moved to one. */
  projects?: readonly ProjectChoice[]
  onMove?: (task: TaskItem, project: string) => void
}

function Due({ due, today, done }: { due: string; today: string; done: boolean }) {
  const { t, i18n } = useTranslation()
  const state = done ? 'later' : dueState(due, today)
  if (state === 'today') {
    return <span className="flex-none text-[12px] font-medium text-primary">{t('tasks.today')}</span>
  }
  const date = <span>{formatDate(dayDate(due), i18n.language)}</span>
  if (state === 'overdue') {
    return (
      <span className="flex flex-none gap-1 text-[12px] font-medium text-primary">
        <span>{t('tasks.overdue')}</span>
        <span aria-hidden>·</span>
        {date}
      </span>
    )
  }
  return <span className="flex-none text-[12px] text-muted-foreground">{date}</span>
}

/**
 * Tasks with a checkbox (ticking completes, unticking reopens), the title,
 * the due date (overdue and today stand out), the priority when it is not
 * normal, and a delete button.
 */
export function TaskList({ tasks, today, onToggle, onDelete, projects = [], onMove }: TaskListProps) {
  const { t } = useTranslation()
  return (
    <ul aria-label={t('tasks.list')} className="flex flex-col py-1">
      {tasks.map((task) => (
        <li
          key={task.id}
          aria-label={task.title}
          className="group flex min-h-8 items-center gap-2.5 px-3 hover:bg-accent"
        >
          <Checkbox
            checked={task.done}
            aria-label={t('tasks.toggle', { title: task.title })}
            onCheckedChange={(checked) => {
              onToggle(task, checked === true)
            }}
          />
          <span className={cn('min-w-0 flex-1 truncate', task.done && 'text-muted-foreground line-through')}>
            {task.title}
          </span>
          {task.due !== undefined && <Due due={task.due} today={today} done={task.done} />}
          {task.priority !== 'normal' && (
            <Badge variant={task.priority === 'high' ? 'accent' : 'outline'}>
              {t(`tasks.priority.${task.priority}`)}
            </Badge>
          )}
          {projects.length > 0 && onMove !== undefined && (
            <MoveToProjectSelect
              projects={projects}
              project={task.project ?? ''}
              name={task.title}
              onMove={(project) => {
                onMove(task, project)
              }}
            />
          )}
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t('tasks.delete', { title: task.title })}
            className="flex-none text-muted-foreground opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [&_svg]:size-3.5"
            onClick={() => {
              onDelete(task)
            }}
          >
            <Trash2 aria-hidden />
          </Button>
        </li>
      ))}
    </ul>
  )
}
