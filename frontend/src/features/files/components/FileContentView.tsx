import { ShieldAlert } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Badge } from '@/shared/ui/badge'
import { fileName, type FileContent } from '../model/data'

export interface FileContentViewProps {
  file: FileContent
  /** Height cap of the content (the thread); none in the side panel. */
  compact?: boolean
}

/**
 * Preview of a text file: monospace content as plain text (never markup),
 * a notice when it is truncated, a badge when it was downloaded.
 */
export function FileContentView({ file, compact = false }: FileContentViewProps) {
  const { t, i18n } = useTranslation()
  const name = fileName(file.path)
  return (
    <figure aria-label={t('files.previewOf', { name })} className="m-0 flex flex-col">
      {(file.downloaded || file.truncated) && (
        <figcaption className="flex flex-wrap items-center gap-2 border-b px-3 py-1.5 text-[12px] text-muted-foreground">
          {file.downloaded && (
            <Badge variant="accent">
              <ShieldAlert aria-hidden className="size-3" />
              {t('files.downloaded')}
            </Badge>
          )}
          {file.truncated && <span>{t('files.truncated', { size: formatBytes(file.size, i18n.language) })}</span>}
        </figcaption>
      )}
      {file.content === '' ? (
        <p className="px-3 py-2 text-muted-foreground">{t('files.empty')}</p>
      ) : (
        <pre
          className={
            compact
              ? 'm-0 max-h-64 overflow-auto px-3 py-2 font-mono text-[12px] whitespace-pre-wrap break-words'
              : 'm-0 px-4 py-3 font-mono text-[12px] whitespace-pre-wrap break-words'
          }
        >
          {file.content}
        </pre>
      )}
    </figure>
  )
}
