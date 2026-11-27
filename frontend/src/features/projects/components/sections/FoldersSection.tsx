import { Folder, Plus, Trash2 } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { outsideProjectFolders, pickProjectFolder, setProjectFolders } from '../../api/projects_folders'
import type { ProjectSectionProps } from '../sections'

/**
 * The working folders of a project (E30-5, ADR 0082): in its
 * conversations the files tools reach only these, among the folders the
 * user allows. Each change is saved at once. A saved folder no longer
 * inside the allowed folders is marked: the list is refused until it is
 * removed.
 */
export function FoldersSection({ project, onChanged }: ProjectSectionProps) {
  const { t } = useTranslation()
  const title = useId()
  const [error, setError] = useState<unknown>(undefined)
  const [busy, setBusy] = useState(false)
  const [outside, setOutside] = useState<string[]>([])
  const folders = project.folders.join('\n')

  useEffect(() => {
    let live = true
    outsideProjectFolders(project.id).then(
      (list) => {
        if (live) setOutside(list)
      },
      () => {
        if (live) setOutside([])
      },
    )
    return () => {
      live = false
    }
  }, [project.id, folders])

  const save = async (folders: string[]) => {
    setBusy(true)
    try {
      await setProjectFolders(project.id, folders)
      setError(undefined)
      onChanged()
    } catch (failure: unknown) {
      setError(failure)
    } finally {
      setBusy(false)
    }
  }
  const add = async () => {
    // Busy while the picker is open: a second click opens no second one.
    setBusy(true)
    try {
      const folder = await pickProjectFolder()
      if (folder !== '') {
        await save([...project.folders, folder])
      }
    } catch (failure: unknown) {
      setError(failure)
    } finally {
      setBusy(false)
    }
  }

  return (
    <section aria-labelledby={title} className="flex flex-col gap-3">
      <h2 id={title} className="text-[15px] font-semibold">
        {t('projects.folders.title')}
      </h2>
      <p className="text-[13px] text-muted-foreground">{t('projects.folders.description')}</p>
      {project.folders.length === 0 ? (
        <p className="text-[13px] text-muted-foreground">{t('projects.folders.empty')}</p>
      ) : (
        <ul className="flex flex-col gap-1">
          {project.folders.map((folder) => (
            <li key={folder} className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5">
              <Folder aria-hidden className="size-4 text-muted-foreground" />
              <code className="flex-1 font-mono text-[12px]">{folder}</code>
              {outside.includes(folder) && (
                <span className="text-[12px] text-destructive">{t('projects.folders.notAllowed')}</span>
              )}
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={busy}
                aria-label={t('projects.folders.remove', { path: folder })}
                onClick={() => {
                  void save(project.folders.filter((f) => f !== folder))
                }}
              >
                <Trash2 aria-hidden className="size-3.5" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      {error !== undefined && (
        <p role="alert" className="text-[13px] text-destructive">
          <ErrorMessage error={error} />
        </p>
      )}
      <div>
        <Button
          variant="secondary"
          disabled={busy}
          onClick={() => {
            void add()
          }}
        >
          <Plus aria-hidden className="size-4" />
          {t('projects.folders.add')}
        </Button>
      </div>
    </section>
  )
}
