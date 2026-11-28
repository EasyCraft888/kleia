import { ArrowRightLeft, FolderKanban, FolderMinus } from 'lucide-react'
import { useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu'
import { moveConversation, type MoveReport, type Project } from '../api/projects'

export interface ConversationProjectProps {
  conversationId: string
  /** The id of its project, "" for none. */
  projectId: string
  /** Every project, archived ones included (useProjects). */
  projects: readonly Project[]
}

/** What the last move did: where to, and what it removed. */
interface Moved {
  to: string
  report: MoveReport
}

/**
 * The project of a conversation, in the conversation panel (E30-9), and
 * "Move to…": into another project that is not archived, or out of its
 * own. A move says what it removed from the conversation's own settings
 * (ADR 0082, the MoveReport).
 */
export function ConversationProject({ conversationId, projectId, projects }: ConversationProjectProps) {
  const { t } = useTranslation()
  const title = useId()
  const [moved, setMoved] = useState<Moved | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const current = projects.find((p) => p.id === projectId)
  const targets = projects.filter((p) => !p.archived && p.id !== projectId)

  const move = (to: string) => {
    moveConversation(conversationId, to)
      .then((report) => {
        setError(undefined)
        setMoved({ to, report })
      })
      .catch((failure: unknown) => {
        setMoved(undefined)
        setError(failure)
      })
  }
  const destination = moved === undefined ? undefined : projects.find((p) => p.id === moved.to)

  return (
    <section aria-labelledby={title} className="flex flex-col gap-1.5">
      <h3 id={title} className="text-[13px] font-semibold">
        {t('projects.move.title')}
      </h3>
      <div className="flex items-center gap-2">
        <FolderKanban aria-hidden className="size-4 flex-none text-muted-foreground" />
        <span className="min-w-0 flex-1 truncate text-[13px]">{current?.name ?? t('projects.move.none')}</span>
        <DropdownMenu>
          <DropdownMenuTrigger className="inline-flex h-7 flex-none cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-[12px] hover:bg-accent">
            <ArrowRightLeft aria-hidden className="size-3.5" />
            {t('projects.move.trigger')}
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {targets.map((p) => (
              <DropdownMenuItem
                key={p.id}
                onSelect={() => {
                  move(p.id)
                }}
              >
                <FolderKanban aria-hidden />
                {p.name}
              </DropdownMenuItem>
            ))}
            {targets.length === 0 && <DropdownMenuItem disabled>{t('projects.move.noOther')}</DropdownMenuItem>}
            {projectId !== '' && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  onSelect={() => {
                    move('')
                  }}
                >
                  <FolderMinus aria-hidden />
                  {t('projects.move.out')}
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {moved !== undefined && (
        <div role="status" className="flex flex-col gap-1 text-[12px] text-muted-foreground">
          <p>
            {moved.to === ''
              ? t('projects.move.movedOut')
              : t('projects.move.moved', { name: destination?.name ?? '' })}
          </p>
          {moved.report.droppedRules.length > 0 && (
            <p>{t('projects.move.droppedRules', { list: moved.report.droppedRules.join(', ') })}</p>
          )}
          {moved.report.droppedGrants.length > 0 && (
            <p>{t('projects.move.droppedGrants', { list: moved.report.droppedGrants.join(', ') })}</p>
          )}
          {moved.report.modelChanged && <p>{t('projects.move.modelChanged')}</p>}
          {moved.report.modelError !== '' && (
            <p>
              {t('projects.move.modelError')} <ErrorMessage error={{ code: moved.report.modelError }} />
            </p>
          )}
        </div>
      )}
      {error !== undefined && (
        <p className="text-[12px] text-destructive">
          <ErrorMessage error={error} />
        </p>
      )}
    </section>
  )
}
