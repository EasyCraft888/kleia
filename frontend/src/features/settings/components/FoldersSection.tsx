import { Folder, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'

export interface FoldersSectionProps {
  folders: readonly string[]
  onSave: (folders: string[]) => Promise<boolean>
}

/** Folders the files module may access. */
export function FoldersSection({ folders, onSave }: FoldersSectionProps) {
  const { t } = useTranslation()
  const [path, setPath] = useState('')
  return (
    <div className="flex flex-col gap-3">
      <p className="text-muted-foreground">{t('settings.folders.description')}</p>
      {folders.length === 0 && <p className="text-muted-foreground">{t('settings.folders.empty')}</p>}
      <ul className="flex flex-col gap-1">
        {folders.map((f) => (
          <li key={f} className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5">
            <Folder aria-hidden className="size-4 text-muted-foreground" />
            <code className="flex-1 font-mono text-[12px]">{f}</code>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t('settings.folders.remove', { path: f })}
              onClick={() => {
                void onSave(folders.filter((x) => x !== f))
              }}
            >
              <Trash2 aria-hidden className="size-3.5" />
            </Button>
          </li>
        ))}
      </ul>
      <form
        className="flex items-center gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          void onSave([...folders, path]).then((ok) => {
            if (ok) {
              setPath('')
            }
          })
        }}
      >
        <Input
          aria-label={t('settings.folders.path')}
          placeholder={t('settings.folders.path')}
          className="max-w-md font-mono"
          value={path}
          onChange={(e) => {
            setPath(e.target.value)
          }}
        />
        <Button type="submit" disabled={path.trim() === ''}>
          <Plus aria-hidden className="size-4" />
          {t('settings.folders.add')}
        </Button>
      </form>
    </div>
  )
}
