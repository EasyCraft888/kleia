import { ArrowLeft, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { ErrorMessage, toAppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatDate } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Markdown } from '@/shared/ui/markdown'
import { Textarea } from '@/shared/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import { createNote, deleteNote, getNote, openExternal, updateNote } from '../api/notes'
import { parseNote, type NoteItem } from '../model/data'
import { refreshNotes, useNotes } from '../model/useNotes'
import type { LeaveGuard } from './guard'

export interface NoteEditorProps {
  /** The note to edit; a new note when undefined. */
  id?: string | undefined
  onBack: () => void
  /** The note was deleted: the editor is left without asking. */
  onDeleted: () => void
  /** Told whether the editor holds unsaved changes. */
  onDirtyChange: (dirty: boolean) => void
  /** Asks the user before dropping the unsaved changes, then runs `proceed`. */
  confirmDiscard: LeaveGuard
}

async function fetchNote(id: string): Promise<NoteItem> {
  const note = parseNote(await getNote(id))
  if (note === undefined) {
    throw new Error('notes: unreadable note')
  }
  return note
}

/**
 * The editor of a note: its title and its Markdown source, with a preview.
 * Saving is explicit (button, Cmd/Ctrl+S) and carries the version loaded: a
 * note changed meanwhile is not overwritten (notes.conflict). A note that
 * changes elsewhere while the editor has no unsaved change is reloaded.
 */
export function NoteEditor({ id, onBack, onDeleted, onDirtyChange, confirmDiscard }: NoteEditorProps) {
  const { t, i18n } = useTranslation()
  const notes = useNotes()
  const [loaded, setLoaded] = useState<NoteItem | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)
  const [title, setTitle] = useState('')
  const [body, setBody] = useState('')
  const [mode, setMode] = useState<'edit' | 'preview'>('edit')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<unknown>(undefined)
  const [conflict, setConflict] = useState<unknown>(undefined)
  const [confirmingDelete, setConfirmingDelete] = useState(false)

  const show = useCallback((note: NoteItem) => {
    setLoaded(note)
    setTitle(note.title)
    setBody(note.body)
    setConflict(undefined)
    setError(undefined)
  }, [])
  const reload = useCallback(
    (noteId: string) => {
      fetchNote(noteId).then(show, setFailure)
    },
    [show],
  )

  useEffect(() => {
    if (id === undefined) {
      return
    }
    let active = true
    fetchNote(id).then(
      (note) => {
        if (active) {
          show(note)
        }
      },
      (e: unknown) => {
        if (active) {
          setFailure(e)
        }
      },
    )
    return () => {
      active = false
    }
  }, [id, show])

  const dirty = loaded === undefined ? id === undefined && (title !== '' || body !== '') : title !== loaded.title || body !== loaded.body
  useEffect(() => {
    onDirtyChange(dirty)
  }, [dirty, onDirtyChange])

  // A change elsewhere (the assistant, a hand edit): reloaded when nothing
  // would be lost; otherwise the save will say it conflicts.
  // Each newer version is fetched once.
  const loadedId = loaded?.id
  const remote = notes.status === 'loaded' ? notes.notes.find((n) => n.id === loadedId)?.updated : undefined
  const stale = remote !== undefined && remote !== loaded?.updated ? remote : undefined
  const fetched = useRef<string | undefined>(undefined)
  useEffect(() => {
    if (stale !== undefined && !dirty && loadedId !== undefined && fetched.current !== stale) {
      fetched.current = stale
      reload(loadedId)
    }
  }, [stale, dirty, loadedId, reload])

  const save = async () => {
    if (saving || !dirty) {
      return
    }
    setSaving(true)
    setError(undefined)
    try {
      const saved = parseNote(
        loaded === undefined ? await createNote(title, body) : await updateNote(loaded.id, title, body, loaded.updated),
      )
      if (saved !== undefined) {
        setLoaded(saved)
        setTitle(saved.title)
      }
    } catch (e: unknown) {
      if (toAppError(e).code === 'notes.conflict') {
        setConflict(e)
      } else {
        setError(e)
      }
    } finally {
      setSaving(false)
      refreshNotes()
    }
  }
  const remove = async (noteId: string) => {
    setConfirmingDelete(false)
    try {
      await deleteNote(noteId)
      onDeleted()
    } catch (e: unknown) {
      setError(e)
    } finally {
      refreshNotes()
    }
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
      e.preventDefault()
      void save()
    }
  }

  const header = (
    <div className="flex items-center gap-2 border-b px-2 py-2">
      <Button variant="ghost" size="sm" onClick={onBack}>
        <ArrowLeft aria-hidden />
        {t('notes.back')}
      </Button>
      {loaded !== undefined && (
        <Button
          variant="ghost"
          size="sm"
          className="ml-auto"
          onClick={() => {
            setConfirmingDelete(true)
          }}
        >
          <Trash2 aria-hidden />
          {t('notes.delete')}
        </Button>
      )}
      <Dialog open={confirmingDelete} onOpenChange={setConfirmingDelete}>
        <DialogContent role="alertdialog" className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('notes.confirmDelete.title', { title: loaded?.title ?? '' })}</DialogTitle>
            <DialogDescription>{t('notes.confirmDelete.description')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              onClick={() => {
                setConfirmingDelete(false)
              }}
            >
              {t('notes.confirmDelete.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                if (loaded !== undefined) {
                  void remove(loaded.id)
                }
              }}
            >
              {t('notes.confirmDelete.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
  if (failure !== undefined) {
    return (
      <div className="flex flex-col">
        {header}
        <p className="px-3 py-2 text-primary">
          <ErrorMessage error={failure} />
        </p>
      </div>
    )
  }
  if (id !== undefined && loaded === undefined) {
    return (
      <div className="flex flex-col">
        {header}
        <p className="px-3 py-2 text-muted-foreground">{t('notes.loading')}</p>
      </div>
    )
  }
  return (
    <div className="flex h-full flex-col" onKeyDown={onKeyDown}>
      {header}
      <div className="flex flex-col gap-2 px-3 py-2.5">
        <Input
          aria-label={t('notes.title')}
          placeholder={t('notes.titlePlaceholder')}
          className="text-[15px] font-semibold"
          value={title}
          onChange={(e) => {
            setTitle(e.target.value)
          }}
        />
        <div className="flex items-center gap-2 text-[12px] text-muted-foreground">
          <ToggleGroup
            type="single"
            aria-label={t('notes.mode')}
            value={mode}
            onValueChange={(v) => {
              if (v === 'edit' || v === 'preview') {
                setMode(v)
              }
            }}
          >
            <ToggleGroupItem value="edit">{t('notes.edit')}</ToggleGroupItem>
            <ToggleGroupItem value="preview">{t('notes.preview')}</ToggleGroupItem>
          </ToggleGroup>
          <span className="mr-auto truncate">
            {dirty ? (
              <span className="text-foreground">{t('notes.unsaved')}</span>
            ) : (
              loaded !== undefined && t('notes.updated', { date: formatDate(new Date(loaded.updated), i18n.language) })
            )}
          </span>
          <Button variant="primary" size="sm" disabled={!dirty || saving} onClick={() => void save()}>
            {saving ? t('notes.saving') : t('notes.save')}
          </Button>
        </div>
        {conflict !== undefined && (
          <div className="flex flex-col gap-2 rounded-md border border-primary/40 px-3 py-2">
            <p className="text-primary">
              <ErrorMessage error={conflict} />
            </p>
            <div className="flex justify-end gap-2">
              <Button
                size="sm"
                onClick={() => {
                  setConflict(undefined)
                }}
              >
                {t('notes.conflict.keep')}
              </Button>
              <Button
                size="sm"
                variant="primary"
                onClick={() => {
                  if (loaded !== undefined) {
                    const noteId = loaded.id
                    confirmDiscard(() => {
                      reload(noteId)
                    })
                  }
                }}
              >
                {t('notes.conflict.reload')}
              </Button>
            </div>
          </div>
        )}
        {error !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={error} />
          </p>
        )}
      </div>
      <div className="min-h-0 flex-1 px-3 pb-3">
        {mode === 'edit' ? (
          <Textarea
            aria-label={t('notes.body')}
            className="min-h-64 rounded-md border font-mono text-[13px]"
            value={body}
            onChange={(e) => {
              setBody(e.target.value)
            }}
          />
        ) : body.trim() === '' ? (
          <p className="text-muted-foreground">{t('notes.emptyPreview')}</p>
        ) : (
          <Markdown onOpenLink={openExternal}>{body}</Markdown>
        )}
      </div>
    </div>
  )
}
