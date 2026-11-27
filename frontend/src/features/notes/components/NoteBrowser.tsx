import { Plus, Search } from 'lucide-react'
import { useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import {
  ALL_PROJECTS,
  admits,
  currentFilter,
  ProjectFilterSelect,
  showsProjectFilter,
  useProjectChoices,
} from '@/shared/projects'
import { searchNotes } from '../api/notes'
import { listProjectChoices, moveNoteToProject, onProjectsChanged } from '../api/projects'
import { parseEntries, type NoteEntry } from '../model/data'
import { refreshNotes, useNotes } from '../model/useNotes'
import { NoteEntries } from './NoteEntries'

type Found = { status: 'loading' } | { status: 'loaded'; notes: NoteEntry[] } | { status: 'failed'; error: unknown }

/** The search of the notes: the hits of a query, fetched again on every change of the notes. */
function useSearch(query: string): Found | undefined {
  const notes = useNotes()
  const [found, setFound] = useState<Found>({ status: 'loading' })
  const q = query.trim()
  useEffect(() => {
    if (q === '') {
      return
    }
    let active = true
    searchNotes(q)
      .then((data) => {
        if (active) {
          setFound({ status: 'loaded', notes: parseEntries(data) ?? [] })
        }
      })
      .catch((error: unknown) => {
        if (active) {
          setFound({ status: 'failed', error })
        }
      })
    return () => {
      active = false
    }
  }, [q, notes])
  return q === '' ? undefined : found
}

export interface NoteBrowserProps {
  onOpen: (id: string) => void
  onNew: () => void
}

/** The list of the notes, the most recently updated first, with a search and "New note". */
export function NoteBrowser({ onOpen, onNew }: NoteBrowserProps) {
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState(ALL_PROJECTS)
  const [moveError, setMoveError] = useState<unknown>(undefined)
  const { projects, error: projectsError } = useProjectChoices(listProjectChoices, onProjectsChanged)
  const shownFilter = currentFilter(filter, projects)
  const all = useNotes()
  const found = useSearch(query)
  const unfiltered = found ?? all
  const shown =
    unfiltered.status === 'loaded'
      ? { ...unfiltered, notes: unfiltered.notes.filter((n) => admits(shownFilter, n.project ?? '', projects)) }
      : unfiltered
  const move = (id: string, project: string) => {
    moveNoteToProject(id, project)
      .then(() => {
        setMoveError(undefined)
      })
      .catch((error: unknown) => {
        setMoveError(error)
      })
      .finally(refreshNotes)
  }
  let body
  switch (shown.status) {
    case 'loading':
      body = <p className="px-3 py-2 text-muted-foreground">{t('notes.loading')}</p>
      break
    case 'failed':
      body = (
        <p className="px-3 py-2 text-primary">
          <ErrorMessage error={shown.error} />
        </p>
      )
      break
    case 'loaded':
      if (shown.notes.length === 0) {
        body = (
          <p className="px-3 py-2 text-muted-foreground">
            {found === undefined ? t('notes.none') : t('notes.noResults', { query: query.trim() })}
          </p>
        )
      } else {
        body = (
          <NoteEntries notes={shown.notes} label={t('notes.list')} onOpen={onOpen} projects={projects} onMove={move} />
        )
      }
  }
  return (
    <div className="flex flex-col">
      <div className="flex items-center gap-2 border-b px-3 py-2.5">
        <div className="relative min-w-0 flex-1">
          <Search aria-hidden className="pointer-events-none absolute top-2 left-2.5 size-4 text-muted-foreground" />
          <Input
            type="search"
            aria-label={t('notes.search')}
            placeholder={t('notes.searchPlaceholder')}
            className="pl-8"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
            }}
          />
        </div>
        {showsProjectFilter(shownFilter, projects) && (
          <ProjectFilterSelect projects={projects} value={shownFilter} onChange={setFilter} />
        )}
        <Button variant="primary" size="sm" onClick={onNew}>
          <Plus aria-hidden />
          {t('notes.new')}
        </Button>
      </div>
      {projectsError !== undefined && (
        <p className="px-3 pt-2 text-primary">
          <ErrorMessage error={projectsError} />
        </p>
      )}
      {moveError !== undefined && (
        <p className="px-3 pt-2 text-primary">
          <ErrorMessage error={moveError} />
        </p>
      )}
      {body}
    </div>
  )
}
