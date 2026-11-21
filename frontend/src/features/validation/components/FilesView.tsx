import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Checkbox } from '@/shared/ui/checkbox'
import type { FileEntry } from '../model/describe'

export interface FilesViewProps {
  files: readonly FileEntry[]
  selected: ReadonlySet<string>
  onToggle: (path: string, checked: boolean) => void
}

/** Files of the action, each with a checkbox: uncheck to keep it. */
export function FilesView({ files, selected, onToggle }: FilesViewProps) {
  const { t, i18n } = useTranslation()
  return (
    <fieldset className="rounded-md border bg-background">
      <legend className="sr-only">{t('validation.files')}</legend>
      <div className="border-b px-3 py-1.5 text-[12px] text-muted-foreground">{t('validation.uncheckToKeep')}</div>
      <ul className="max-h-48 overflow-y-auto">
        {files.map((f) => (
          <li key={f.path} className="flex items-center gap-2.5 px-3 py-1.5">
            <Checkbox
              aria-label={f.path}
              checked={selected.has(f.path)}
              onCheckedChange={(checked) => {
                onToggle(f.path, checked === true)
              }}
            />
            <span className="min-w-0 flex-1 truncate font-mono text-[12px]">{f.path}</span>
            {f.size !== undefined && (
              <span className="font-mono text-[12px] text-muted-foreground">{formatBytes(f.size, i18n.language)}</span>
            )}
          </li>
        ))}
      </ul>
    </fieldset>
  )
}
