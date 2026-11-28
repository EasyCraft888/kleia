import { useEffect, useState } from 'react'
import { ErrorMessage, toAppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { deleteProject, projectConversations, type DeleteMode, type Project } from '../api/projects'

export interface DeleteProjectDialogProps {
  project: Project
  open: boolean
  onOpenChange: (open: boolean) => void
  onDeleted: (mode: DeleteMode) => void
  /**
   * Conversations of the project were deleted, whether the deletion of the
   * project then succeeded or not: the shell leaves the one it shows.
   */
  onConversationsDeleted?: (ids: readonly string[]) => void
}

/**
 * Confirms the deletion of a project. When it holds conversations, it asks
 * whether to move them out of the project or to delete them too (ADR 0082,
 * § Creating, moving, deleting).
 */
export function DeleteProjectDialog({ open, onOpenChange, ...rest }: DeleteProjectDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent role="alertdialog" className="gap-4 p-5">
        {/* Mounted at each opening: the count is taken afresh. */}
        {open && <Question onOpenChange={onOpenChange} {...rest} />}
      </DialogContent>
    </Dialog>
  )
}

function Question({
  project,
  onOpenChange,
  onDeleted,
  onConversationsDeleted,
}: Omit<DeleteProjectDialogProps, 'open'>) {
  const { t } = useTranslation()
  // The ids of its conversations, undefined while counting.
  const [ids, setIds] = useState<readonly string[] | undefined>(undefined)
  // A conversation joined the project while the question was asked.
  const [joined, setJoined] = useState(false)
  const [error, setError] = useState<unknown>(undefined)
  const [busy, setBusy] = useState(false)
  const [seq, setSeq] = useState(0)

  useEffect(() => {
    let active = true
    projectConversations(project.id)
      .then((list) => {
        if (active) {
          setIds(list.map((c) => c.id))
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
  }, [project.id, seq])

  // Some conversations may have gone before a failure: those no longer in
  // the project.
  const reportDeleted = (before: readonly string[]) => {
    projectConversations(project.id)
      .then((list) => {
        const left = new Set(list.map((c) => c.id))
        const gone = before.filter((id) => !left.has(id))
        if (gone.length > 0) {
          onConversationsDeleted?.(gone)
        }
      })
      .catch(() => {
        // The project itself is gone: so are all of them.
        onConversationsDeleted?.(before)
      })
  }
  const count = ids?.length
  const remove = (mode: DeleteMode) => {
    setBusy(true)
    deleteProject(project.id, mode)
      .then(() => {
        if (mode === 'delete_conversations' && ids !== undefined) {
          onConversationsDeleted?.(ids)
        }
        onOpenChange(false)
        onDeleted(mode)
      })
      .catch((failure: unknown) => {
        if (mode === 'delete_conversations' && ids !== undefined) {
          reportDeleted(ids)
        }
        // A conversation was created meanwhile: count again, and ask.
        if (toAppError(failure).code === 'project.not_empty') {
          setIds(undefined)
          setJoined(true)
          setSeq((n) => n + 1)
        } else {
          setError(failure)
        }
      })
      .finally(() => {
        setBusy(false)
      })
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('projects.delete.title', { name: project.name })}</DialogTitle>
        {joined && <p className="text-[13px] text-muted-foreground">{t('projects.delete.joined')}</p>}
        <DialogDescription>
          {count === undefined
            ? t('projects.delete.loading')
            : count === 0
              ? t('projects.delete.empty')
              : t('projects.delete.withConversations', { name: project.name, count })}
        </DialogDescription>
      </DialogHeader>
      {error !== undefined && (
        <p className="text-[13px] text-destructive">
          <ErrorMessage error={error} />
        </p>
      )}
      <DialogFooter>
        <Button
          onClick={() => {
            onOpenChange(false)
          }}
        >
          {t('projects.delete.cancel')}
        </Button>
        {count === 0 && (
          <Button
            variant="destructive"
            disabled={busy}
            onClick={() => {
              remove('')
            }}
          >
            {t('projects.delete.confirm')}
          </Button>
        )}
        {count !== undefined && count > 0 && (
          <>
            <Button
              disabled={busy}
              onClick={() => {
                remove('move_out')
              }}
            >
              {t('projects.delete.moveOut', { count })}
            </Button>
            <Button
              variant="destructive"
              disabled={busy}
              onClick={() => {
                remove('delete_conversations')
              }}
            >
              {t('projects.delete.deleteConversations', { count })}
            </Button>
          </>
        )}
      </DialogFooter>
    </>
  )
}
