import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import {
  ALL_PROJECTS,
  admits,
  currentFilter,
  MoveToProjectSelect,
  ProjectFilterSelect,
  showsProjectFilter,
  useProjectChoices,
} from '@/shared/projects'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from '@/shared/ui/dialog'
import type { Memory } from '../api/memory'
import { listProjectChoices, onProjectsChanged } from '../api/projects'
import { formatSavedOn } from '../model/date'
import { useMemories } from '../model/useMemories'

/**
 * The memories Kleia saved (Settings › Modules › Memory): text and saved
 * date, each deletable after a confirmation. No edit, no delete-all.
 */
export function MemoryList() {
  const { t, i18n } = useTranslation()
  const { memories: all, error, remove, move } = useMemories()
  const [pending, setPending] = useState<Memory | undefined>(undefined)
  const [filter, setFilter] = useState(ALL_PROJECTS)
  const { projects, error: projectsError } = useProjectChoices(listProjectChoices, onProjectsChanged)
  const shownFilter = currentFilter(filter, projects)
  const memories = all?.filter((m) => admits(shownFilter, m.project, projects))

  return (
    <section aria-labelledby="memory-list-title" className="flex flex-col gap-2 border-t pt-3">
      <h3 id="memory-list-title" className="font-semibold">
        {t('memory.title')}
      </h3>
      <p className="text-[12px] text-muted-foreground">{t('memory.hint')}</p>
      {showsProjectFilter(shownFilter, projects) && (
        <div>
          <ProjectFilterSelect projects={projects} value={shownFilter} onChange={setFilter} />
        </div>
      )}
      {projectsError !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={projectsError} />
        </p>
      )}
      {error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      {memories?.length === 0 && (
        <p className="text-muted-foreground">{t('memory.empty')}</p>
      )}
      {memories !== undefined && memories.length > 0 && (
        <ul className="flex flex-col divide-y rounded-md border">
          {memories.map((m) => (
            <li key={m.id} aria-label={m.text} className="flex items-start gap-3 px-3 py-2">
              <div className="min-w-0 flex-1">
                <p className="break-words">{m.text}</p>
                <p className="text-[12px] text-muted-foreground">
                  {t('memory.savedOn', { date: formatSavedOn(m.createdAt, i18n.language) })}
                </p>
              </div>
              {projects.length > 0 && (
                <MoveToProjectSelect
                  projects={projects}
                  project={m.project}
                  name={m.text}
                  onMove={(project) => {
                    move(m.id, project)
                  }}
                />
              )}
              <Button
                size="sm"
                variant="ghost"
                aria-label={t('memory.deleteOne', { text: m.text })}
                onClick={() => {
                  setPending(m)
                }}
              >
                <Trash2 aria-hidden className="size-4" />
                {t('memory.delete')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <Dialog
        open={pending !== undefined}
        onOpenChange={(open) => {
          if (!open) {
            setPending(undefined)
          }
        }}
      >
        <DialogContent className="gap-3 p-5">
          <DialogTitle>{t('memory.confirm.title')}</DialogTitle>
          <DialogDescription className="break-words text-foreground">{pending?.text}</DialogDescription>
          <p className="text-[12px] text-muted-foreground">{t('memory.confirm.permanent')}</p>
          <DialogFooter>
            <Button
              onClick={() => {
                setPending(undefined)
              }}
            >
              {t('memory.confirm.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                if (pending !== undefined) {
                  remove(pending.id)
                }
                setPending(undefined)
              }}
            >
              {t('memory.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}
