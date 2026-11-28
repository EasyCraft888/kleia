import { useEffect, useId, useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { onItemsChanged, projectItems, type ProjectItems } from '../../api/projects_items'
import type { ProjectSectionProps } from '../sections'

function Group({ title, empty, children }: { title: string; empty: boolean; children: ReactNode }) {
  const { t } = useTranslation()
  const id = useId()
  return (
    <section aria-labelledby={id} className="flex flex-col gap-1">
      <h3 id={id} className="text-[13px] font-medium">
        {title}
      </h3>
      {empty ? (
        <p className="text-[12px] text-muted-foreground">{t('projects.items.none')}</p>
      ) : (
        <ul className="flex flex-col gap-0.5">{children}</ul>
      )}
    </section>
  )
}

/**
 * The notes, tasks and memories attached to the project (E30-7): listed
 * only; the user attaches an item from the Notes, Tasks and Memory panels.
 * Reloaded whenever a note, a task or a memory changes.
 */
export function ItemsSection({ project }: ProjectSectionProps) {
  const { t } = useTranslation()
  const titleId = useId()
  const [items, setItems] = useState<ProjectItems | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const [seq, setSeq] = useState(0)
  useEffect(
    () =>
      onItemsChanged(() => {
        setSeq((n) => n + 1)
      }),
    [],
  )
  useEffect(() => {
    let active = true
    projectItems(project.id)
      .then((loaded) => {
        if (active) {
          setItems(loaded)
          setError(undefined)
        }
      })
      .catch((failure: unknown) => {
        if (active) {
          setError(failure)
        }
      })
    return () => {
      active = false
    }
  }, [project, seq])

  let body: ReactNode = <p className="text-[13px] text-muted-foreground">{t('projects.items.loading')}</p>
  if (error !== undefined) {
    body = (
      <p className="text-[13px] text-destructive">
        <ErrorMessage error={error} />
      </p>
    )
  } else if (items !== undefined && items.notes.length + items.tasks.length + items.memories.length === 0) {
    body = <p className="text-[13px] text-muted-foreground">{t('projects.items.empty')}</p>
  } else if (items !== undefined) {
    body = (
      <div className="grid gap-4 sm:grid-cols-3">
        <Group title={t('projects.items.notes')} empty={items.notes.length === 0}>
          {items.notes.map((n) => (
            <li key={n.id} className="truncate text-[13px]">
              {n.title}
            </li>
          ))}
        </Group>
        <Group title={t('projects.items.tasks')} empty={items.tasks.length === 0}>
          {items.tasks.map((task) => (
            <li key={task.id} className={cn('truncate text-[13px]', task.done && 'text-muted-foreground line-through')}>
              {task.title}
            </li>
          ))}
        </Group>
        <Group title={t('projects.items.memories')} empty={items.memories.length === 0}>
          {items.memories.map((m) => (
            <li key={m.id} className="text-[13px] break-words">
              {m.text}
            </li>
          ))}
        </Group>
      </div>
    )
  }
  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-2">
      <h2 id={titleId} className="font-semibold">
        {t('projects.items.title')}
      </h2>
      <p className="text-[12px] text-muted-foreground">{t('projects.items.hint')}</p>
      {body}
    </section>
  )
}
