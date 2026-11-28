import { MessageSquare, Plus, ShieldAlert } from 'lucide-react'
import { useCallback, useEffect, useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatListDate } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import {
  createProjectConversation,
  onConversationsChanged,
  projectConversations,
  type Project,
  type ProjectConversation,
} from '../api/projects'

export interface ConversationsSectionProps {
  project: Project
  onOpenConversation: (id: string) => void
  /** Reference date for relative days (tests). */
  now?: Date
}

/**
 * The conversations of a project on its page (E30-9): each opens in the
 * chat; a new one starts in the project, unless it is archived.
 */
export function ConversationsSection({ project, onOpenConversation, now }: ConversationsSectionProps) {
  const { t, i18n } = useTranslation()
  const title = useId()
  const [conversations, setConversations] = useState<ProjectConversation[] | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const [seq, setSeq] = useState(0)
  const reload = useCallback(() => {
    setSeq((n) => n + 1)
  }, [])
  useEffect(() => onConversationsChanged(reload), [reload])
  useEffect(() => {
    let active = true
    projectConversations(project.id)
      .then((list) => {
        if (active) {
          setConversations(list)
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
  }, [project.id, seq])

  const create = () => {
    createProjectConversation(project.id)
      .then((c) => {
        setError(undefined)
        onOpenConversation(c.id)
      })
      .catch(setError)
  }
  const today = now ?? new Date()

  return (
    <section aria-labelledby={title} className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        <h2 id={title} className="mr-auto text-[15px] font-semibold">
          {t('projects.conversations.title')}
        </h2>
        <Button variant="secondary" size="sm" disabled={project.archived} onClick={create}>
          <Plus aria-hidden className="size-4" />
          {t('projects.conversations.new')}
        </Button>
      </div>
      <p className="text-[13px] text-muted-foreground">
        {project.archived ? t('projects.conversations.archived') : t('projects.conversations.description')}
      </p>
      {conversations?.length === 0 && (
        <p className="text-[13px] text-muted-foreground">{t('projects.conversations.empty')}</p>
      )}
      {conversations !== undefined && conversations.length > 0 && (
        <ul className="flex flex-col gap-px">
          {conversations.map((c) => (
            <li key={c.id}>
              <button
                type="button"
                className="flex h-[30px] w-full cursor-pointer items-center gap-2 rounded-sm px-2 text-left text-[13px] hover:bg-accent"
                onClick={() => {
                  onOpenConversation(c.id)
                }}
              >
                <MessageSquare aria-hidden className="size-4 flex-none text-muted-foreground" />
                <span className="min-w-0 flex-1 truncate">
                  {c.title === '' ? t('projects.conversations.untitled') : c.title}
                </span>
                {c.tainted && (
                  <ShieldAlert
                    role="img"
                    aria-label={t('conversations.tainted')}
                    className="size-3.5 flex-none text-primary"
                  />
                )}
                <span className="text-[11px] text-muted-foreground">
                  {formatListDate(c.updatedAt, today, i18n.language)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {error !== undefined && (
        <p className="text-[13px] text-destructive">
          <ErrorMessage error={error} />
        </p>
      )}
    </section>
  )
}
