import { ArrowLeft } from 'lucide-react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { useProject } from '../model/useProjects'
import { ConversationsSection } from './ConversationsSection'
import { SECTIONS, type ProjectSection } from './sections'

export interface ProjectPageProps {
  projectId: string
  /** The sections shown, in their order (default: every registered one). */
  sections?: readonly ProjectSection[]
  /**
   * Opens one of its conversations in the chat. Given, the page starts
   * with the Conversations section (E30-9); the tests of a single section
   * leave it out.
   */
  onOpenConversation?: (id: string) => void
  /** Leaves a page whose project cannot be shown (deleted elsewhere). */
  onBack?: () => void
}

/**
 * The page of one project, in the central area: its conversations, then
 * its sections one under the other, each on its own card, reloaded
 * whenever the projects change. Its header is ProjectHeader.
 */
export function ProjectPage({ projectId, sections = SECTIONS, onOpenConversation, onBack }: ProjectPageProps) {
  const { t } = useTranslation()
  const { project, error, reload } = useProject(projectId)

  if (error !== undefined) {
    return (
      <div className="flex flex-col items-start gap-3 p-6">
        <p className="text-[13px] text-destructive">
          <ErrorMessage error={error} />
        </p>
        {onBack !== undefined && (
          <Button onClick={onBack}>
            <ArrowLeft aria-hidden className="size-4" />
            {t('projects.page.back')}
          </Button>
        )}
      </div>
    )
  }
  if (project === undefined) {
    return <p className="p-6 text-[13px] text-muted-foreground">{t('projects.page.loading')}</p>
  }
  const card = 'rounded-lg border bg-card p-5'
  return (
    <div className="h-full overflow-y-auto px-7 py-6">
      <section aria-label={project.name} className="mx-auto flex max-w-3xl flex-col gap-4">
        {onOpenConversation !== undefined && (
          <div className={card}>
            <ConversationsSection project={project} onOpenConversation={onOpenConversation} />
          </div>
        )}
        {sections.map(({ id, Component }) => (
          // Keyed by project too: no section keeps a draft of another one.
          <div key={`${project.id}:${id}`} className={card}>
            <Component project={project} onChanged={reload} />
          </div>
        ))}
      </section>
    </div>
  )
}
