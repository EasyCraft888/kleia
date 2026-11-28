import { ChevronDown, ChevronRight, FolderKanban, Plus } from 'lucide-react'
import { useId, useState, type KeyboardEvent, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { createProject, type Project } from '../api/projects'

export interface ProjectsNavProps {
  /** Every project, archived ones included (useProjects). */
  projects: readonly Project[]
  /** The project whose page is shown. */
  activeProjectId?: string | undefined
  /** The project of the active conversation: it is unfolded. */
  currentProjectId?: string | undefined
  onOpenProject: (id: string) => void
  /** The conversations of an unfolded project, composed by the shell. */
  renderConversations: (project: Project) => ReactNode
}

function ProjectItem({
  project,
  active,
  unfolded,
  onToggle,
  onOpen,
  children,
}: {
  project: Project
  active: boolean
  unfolded: boolean
  onToggle: () => void
  onOpen: () => void
  children: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <li>
      <div
        className={cn(
          'flex h-[30px] items-center rounded-sm hover:bg-accent',
          active && 'bg-selected font-semibold hover:bg-selected',
        )}
      >
        <button
          type="button"
          aria-expanded={unfolded}
          aria-label={t(unfolded ? 'projects.sidebar.collapse' : 'projects.sidebar.expand', { name: project.name })}
          className="inline-flex size-6 flex-none cursor-pointer items-center justify-center rounded-sm text-muted-foreground hover:bg-accent"
          onClick={onToggle}
        >
          {unfolded ? (
            <ChevronDown aria-hidden className="size-3.5" />
          ) : (
            <ChevronRight aria-hidden className="size-3.5" />
          )}
        </button>
        <button
          type="button"
          aria-current={active ? 'page' : undefined}
          className="flex h-full min-w-0 flex-1 cursor-pointer items-center gap-2 pr-2 text-left"
          onClick={onOpen}
        >
          <FolderKanban aria-hidden className="size-4 flex-none text-muted-foreground" />
          <span className="min-w-0 flex-1 truncate">{project.name}</span>
        </button>
      </div>
      {unfolded && <div className="pl-4">{children}</div>}
    </li>
  )
}

/**
 * The projects of the sidebar (E30-9): each one opens on its page and
 * unfolds on its conversations; the archived ones are put aside under
 * "Archived"; a new project is named in place, then opened.
 */
export function ProjectsNav({
  projects,
  activeProjectId,
  currentProjectId,
  onOpenProject,
  renderConversations,
}: ProjectsNavProps) {
  const { t } = useTranslation()
  const label = useId()
  // What the user unfolded or folded; untouched, only the project of the
  // active conversation is unfolded.
  const [toggled, setToggled] = useState<ReadonlyMap<string, boolean>>(new Map())
  // Untouched, "Archived" unfolds when it holds the open project or the
  // project of the active conversation.
  const [archivedToggled, setArchivedToggled] = useState<boolean | undefined>(undefined)
  const [naming, setNaming] = useState(false)
  const [error, setError] = useState<unknown>(undefined)

  const isUnfolded = (id: string) => toggled.get(id) ?? id === currentProjectId
  const toggle = (id: string) => {
    setToggled((map) => new Map(map).set(id, !(map.get(id) ?? id === currentProjectId)))
  }
  const finish = (value: string | undefined) => {
    if (value === undefined || value.trim() === '') {
      setNaming(false)
      setError(undefined)
      return
    }
    createProject(value)
      .then((created) => {
        setNaming(false)
        setError(undefined)
        onOpenProject(created.id)
      })
      .catch(setError)
  }
  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') {
      finish(event.currentTarget.value)
    } else if (event.key === 'Escape') {
      finish(undefined)
    }
  }
  const item = (project: Project) => (
    <ProjectItem
      key={project.id}
      project={project}
      active={project.id === activeProjectId}
      unfolded={isUnfolded(project.id)}
      onToggle={() => {
        toggle(project.id)
      }}
      onOpen={() => {
        onOpenProject(project.id)
      }}
    >
      {renderConversations(project)}
    </ProjectItem>
  )
  const live = projects.filter((p) => !p.archived)
  const archived = projects.filter((p) => p.archived)
  const archivedOpen = archivedToggled ?? archived.some((p) => p.id === activeProjectId || p.id === currentProjectId)

  return (
    <section aria-labelledby={label} className="flex flex-col gap-px">
      <div className="flex items-center pr-0.5">
        <h2 id={label} className="mr-auto px-2 pt-2 pb-1 text-[12px] font-medium text-muted-foreground">
          {t('projects.sidebar.title')}
        </h2>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('projects.sidebar.new')}
          aria-expanded={naming}
          onClick={() => {
            setNaming((open) => !open)
            setError(undefined)
          }}
        >
          <Plus aria-hidden className="size-3.5" />
        </Button>
      </div>
      {naming && (
        <div className="flex flex-col gap-1 px-1">
          <Input
            autoFocus
            aria-label={t('projects.sidebar.nameLabel')}
            className="h-[30px]"
            onKeyDown={onKeyDown}
            onChange={() => {
              setError(undefined)
            }}
          />
          {error !== undefined && (
            <p className="px-1 text-[12px] text-destructive">
              <ErrorMessage error={error} />
            </p>
          )}
        </div>
      )}
      <ul aria-labelledby={label} className="flex flex-col gap-px">
        {live.map(item)}
      </ul>
      {archived.length > 0 && (
        <>
          <button
            type="button"
            aria-expanded={archivedOpen}
            className="flex h-[26px] cursor-pointer items-center gap-1 rounded-sm px-2 text-left text-[12px] text-muted-foreground hover:bg-accent"
            onClick={() => {
              setArchivedToggled(!archivedOpen)
            }}
          >
            {archivedOpen ? (
              <ChevronDown aria-hidden className="size-3.5" />
            ) : (
              <ChevronRight aria-hidden className="size-3.5" />
            )}
            {t('projects.sidebar.archived', { count: archived.length })}
          </button>
          {archivedOpen && (
            <ul aria-label={t('projects.sidebar.archivedList')} className="flex flex-col gap-px">
              {archived.map(item)}
            </ul>
          )}
        </>
      )}
    </section>
  )
}
