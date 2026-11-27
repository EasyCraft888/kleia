import { useEffect, useState } from 'react'
import { useTranslation } from '@/shared/i18n'

/** A project an item can be attached to (ADR 0082). */
export interface ProjectChoice {
  id: string
  name: string
}

/** The filter value of every item; "" is the items of no project. */
export const ALL_PROJECTS = '*'

/**
 * Whether an item attached to `project` passes the filter: every item, the
 * items of one project, or those of none ("" — which includes an id no
 * project has any more).
 */
export function admits(filter: string, project: string, projects: readonly ProjectChoice[]): boolean {
  if (filter === ALL_PROJECTS) {
    return true
  }
  if (filter === '') {
    return project === '' || !projects.some((p) => p.id === project)
  }
  return project === filter
}

/**
 * The filter in effect: `filter`, unless it names a project the user no
 * longer has (deleted meanwhile), which is every item.
 */
export function currentFilter(filter: string, projects: readonly ProjectChoice[]): string {
  if (filter === ALL_PROJECTS || filter === '' || projects.some((p) => p.id === filter)) {
    return filter
  }
  return ALL_PROJECTS
}

/**
 * Whether a panel shows its project filter: when the user has projects, or
 * while it filters on something else than every item (so it can go back).
 */
export function showsProjectFilter(filter: string, projects: readonly ProjectChoice[]): boolean {
  return projects.length > 0 || filter !== ALL_PROJECTS
}

export interface ProjectFilterSelectProps {
  projects: readonly ProjectChoice[]
  value: string
  onChange: (value: string) => void
}

/** The project filter of a panel: all projects, no project, or one. */
export function ProjectFilterSelect({ projects, value, onChange }: ProjectFilterSelectProps) {
  const { t } = useTranslation()
  return (
    <select
      aria-label={t('projects.items.filter')}
      className="h-8 min-w-0 rounded-md border bg-background px-2 text-[13px]"
      value={value}
      onChange={(e) => {
        onChange(e.target.value)
      }}
    >
      <option value={ALL_PROJECTS}>{t('projects.items.all')}</option>
      <option value="">{t('projects.items.noProject')}</option>
      {projects.map((p) => (
        <option key={p.id} value={p.id}>
          {p.name}
        </option>
      ))}
    </select>
  )
}

export interface MoveToProjectSelectProps {
  projects: readonly ProjectChoice[]
  /** The item's project, "" for none. */
  project: string
  /** The item's name, for the accessible name of the select. */
  name: string
  onMove: (project: string) => void
}

/** "Move to a project" of one item: no project, or one of them. */
export function MoveToProjectSelect({ projects, project, name, onMove }: MoveToProjectSelectProps) {
  const { t } = useTranslation()
  const current = projects.some((p) => p.id === project) ? project : ''
  return (
    <select
      aria-label={t('projects.items.moveOne', { name })}
      className="h-7 max-w-32 flex-none rounded-md border bg-background px-1.5 text-[12px] text-muted-foreground"
      value={current}
      onClick={(e) => {
        e.stopPropagation()
      }}
      onChange={(e) => {
        if (e.target.value !== current) {
          onMove(e.target.value)
        }
      }}
    >
      <option value="">{t('projects.items.noProject')}</option>
      {projects.map((p) => (
        <option key={p.id} value={p.id}>
          {p.name}
        </option>
      ))}
    </select>
  )
}

/** The projects a panel offers, and why they could not be read. */
export interface ProjectChoices {
  /** None until they arrive, or when they cannot be read. */
  projects: ProjectChoice[]
  /** The last failure to read them, until the next success. */
  error: unknown
}

/**
 * The projects the user has, loaded with `load` and again on each change
 * `subscribe` signals. A failure is told: the panel works without them and
 * says so.
 */
export function useProjectChoices(
  load: () => Promise<ProjectChoice[]>,
  subscribe: (listener: () => void) => () => void,
): ProjectChoices {
  const [choices, setChoices] = useState<ProjectChoices>({ projects: [], error: undefined })
  const [seq, setSeq] = useState(0)
  useEffect(
    () =>
      subscribe(() => {
        setSeq((n) => n + 1)
      }),
    [subscribe],
  )
  useEffect(() => {
    let active = true
    load()
      .then((list) => {
        if (active) {
          setChoices({ projects: list, error: undefined })
        }
      })
      .catch((failure: unknown) => {
        if (active) {
          setChoices((before) => ({ projects: before.projects, error: failure }))
        }
      })
    return () => {
      active = false
    }
  }, [load, seq])
  return choices
}
