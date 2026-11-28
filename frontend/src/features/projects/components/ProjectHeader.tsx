import { Archive, ArchiveRestore, Ellipsis, Pencil, Trash2 } from 'lucide-react'
import { useRef, useState, type KeyboardEvent } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/shared/ui/dropdown-menu'
import { Input } from '@/shared/ui/input'
import { renameProject, setProjectArchived, type DeleteMode } from '../api/projects'
import { useProject } from '../model/useProjects'
import { DeleteProjectDialog } from './DeleteProjectDialog'

export interface ProjectHeaderProps {
  projectId: string
  /** The project was deleted: the shell leaves its page. */
  onDeleted: (mode: DeleteMode) => void
  /** Conversations of the project were deleted, even if the project was not. */
  onConversationsDeleted?: (ids: readonly string[]) => void
}

/**
 * The header of a project page (E30-9): its name, renamed in place, and
 * its actions: rename, archive or unarchive, delete.
 */
export function ProjectHeader({ projectId, onDeleted, onConversationsDeleted }: ProjectHeaderProps) {
  const { t } = useTranslation()
  const { project, error: missing } = useProject(projectId)
  const [editing, setEditing] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [error, setError] = useState<unknown>(undefined)
  // The name field, or the confirmation, opens once the menu has closed:
  // otherwise the menu gives the focus back to its trigger.
  const next = useRef<'rename' | 'delete' | undefined>(undefined)

  if (project === undefined) {
    // The page below says why, and offers the way back.
    return (
      <h1 className="min-w-0 flex-1 truncate text-[16px] font-semibold tracking-[-0.01em]">
        {missing === undefined ? '' : t('projects.header.missing')}
      </h1>
    )
  }

  const finish = (value: string | undefined) => {
    if (value === undefined || value.trim() === '' || value.trim() === project.name) {
      setEditing(false)
      setError(undefined)
      return
    }
    renameProject(project.id, value)
      .then(() => {
        setEditing(false)
        setError(undefined)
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
  const archive = (archived: boolean) => {
    setProjectArchived(project.id, archived).catch(setError)
  }

  return (
    <div className="flex min-w-0 flex-1 items-center gap-2">
      {editing ? (
        <Input
          autoFocus
          aria-label={t('projects.header.nameLabel')}
          defaultValue={project.name}
          className="h-8 max-w-sm"
          onKeyDown={onKeyDown}
          onBlur={(event) => {
            finish(event.currentTarget.value)
          }}
        />
      ) : (
        <h1 className="min-w-0 truncate text-[16px] font-semibold tracking-[-0.01em]">{project.name}</h1>
      )}
      {project.archived && <Badge variant="outline">{t('projects.header.archived')}</Badge>}
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t('projects.header.actions', { name: project.name })}
          className="inline-flex size-8 flex-none cursor-pointer items-center justify-center rounded-md text-muted-foreground hover:bg-accent"
        >
          <Ellipsis aria-hidden className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="start"
          onCloseAutoFocus={(event) => {
            const action = next.current
            next.current = undefined
            if (action !== undefined) {
              event.preventDefault()
              if (action === 'rename') {
                setEditing(true)
              } else {
                setConfirming(true)
              }
            }
          }}
        >
          <DropdownMenuItem
            onSelect={() => {
              next.current = 'rename'
            }}
          >
            <Pencil aria-hidden />
            {t('projects.header.rename')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => {
              archive(!project.archived)
            }}
          >
            {project.archived ? <ArchiveRestore aria-hidden /> : <Archive aria-hidden />}
            {project.archived ? t('projects.header.unarchive') : t('projects.header.archive')}
          </DropdownMenuItem>
          <DropdownMenuItem
            className="text-destructive focus:text-destructive [&_svg]:text-destructive"
            onSelect={() => {
              next.current = 'delete'
            }}
          >
            <Trash2 aria-hidden />
            {t('projects.header.delete')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {error !== undefined && (
        <span className="min-w-0 truncate text-[12px] text-destructive">
          <ErrorMessage error={error} />
        </span>
      )}
      <DeleteProjectDialog
        project={project}
        open={confirming}
        onOpenChange={setConfirming}
        onDeleted={onDeleted}
        {...(onConversationsDeleted === undefined ? {} : { onConversationsDeleted })}
      />
    </div>
  )
}
