import { useCallback, useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { getProject, onProjectsChanged, type Project } from '../api/projects'
import { SECTIONS, type ProjectSection } from './sections'

export interface ProjectPageProps {
  projectId: string
  /** The sections shown, in their order (default: every registered one). */
  sections?: readonly ProjectSection[]
}

/**
 * The page of one project: its sections, one under the other, reloaded
 * whenever the projects change. Its header and its mounting in the shell
 * come with E30-9.
 */
export function ProjectPage({ projectId, sections = SECTIONS }: ProjectPageProps) {
  const { t } = useTranslation()
  const [project, setProject] = useState<Project | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const [seq, setSeq] = useState(0)
  const reload = useCallback(() => {
    setSeq((n) => n + 1)
  }, [])
  useEffect(() => onProjectsChanged(reload), [reload])
  useEffect(() => {
    let active = true
    getProject(projectId)
      .then((p) => {
        if (active) {
          setProject(p)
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
  }, [projectId, seq])

  if (error !== undefined) {
    return (
      <p className="text-[13px] text-destructive">
        <ErrorMessage error={error} />
      </p>
    )
  }
  if (project === undefined) {
    return <p className="text-[13px] text-muted-foreground">{t('projects.page.loading')}</p>
  }
  return (
    <section aria-label={project.name} className="flex flex-col gap-6">
      {sections.map(({ id, Component }) => (
        <Component key={id} project={project} onChanged={reload} />
      ))}
    </section>
  )
}
