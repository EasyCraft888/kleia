import { Plus, Search } from 'lucide-react'
import { useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { searchNotes } from '../api/notes'
import { parseEntries, type NoteEntry } from '../model/data'
import { useNotes } from '../model/useNotes'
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
  const all = useNotes()
  const found = useSearch(query)
  const shown = found ?? all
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
        body = <NoteEntries notes={shown.notes} label={t('notes.list')} onOpen={onOpen} />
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
        <Button variant="primary" size="sm" onClick={onNew}>
          <Plus aria-hidden />
          {t('notes.new')}
        </Button>
      </div>
      {body}
    </div>
  )
}
