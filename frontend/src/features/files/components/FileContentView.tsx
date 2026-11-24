import { ShieldAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Badge } from '@/shared/ui/badge'
import { Markdown, MarkdownDocument } from '@/shared/ui/markdown'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import { openExternal } from '../api/files'
import { fileName, type FileContent } from '../model/data'

/** Whether a file is Markdown, by its extension. */
export function isMarkdown(path: string): boolean {
  return /\.(md|mdx|markdown)$/i.test(path)
}

export interface FileContentViewProps {
  file: FileContent
  /** Height cap of the content (the thread); none in the side panel. */
  compact?: boolean
}

/**
 * Preview of a text file: monospace content as plain text (never markup),
 * a notice when it is truncated, a badge when it was downloaded. A Markdown
 * file is rendered by the shared reader (no raw HTML, no remote image),
 * with a switch back to its source.
 */
export function FileContentView({ file, compact = false }: FileContentViewProps) {
  const { t, i18n } = useTranslation()
  const name = fileName(file.path)
  const markdown = isMarkdown(file.path) && file.content !== ''
  const [view, setView] = useState<'rendered' | 'source'>('rendered')
  return (
    <figure aria-label={t('files.previewOf', { name })} className="m-0 flex flex-col">
      {(file.downloaded || file.truncated || markdown) && (
        <figcaption className="flex flex-wrap items-center gap-2 border-b px-3 py-1.5 text-[12px] text-muted-foreground">
          {markdown && (
            <ToggleGroup
              type="single"
              aria-label={t('markdown.view.label')}
              value={view}
              onValueChange={(v) => {
                if (v === 'rendered' || v === 'source') {
                  setView(v)
                }
              }}
            >
              <ToggleGroupItem value="rendered">{t('markdown.view.rendered')}</ToggleGroupItem>
              <ToggleGroupItem value="source">{t('markdown.view.source')}</ToggleGroupItem>
            </ToggleGroup>
          )}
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
      ) : markdown && view === 'rendered' ? (
        compact ? (
          <div className="max-h-64 overflow-auto px-3 py-2 text-[13px]">
            <Markdown onOpenLink={openExternal}>{file.content}</Markdown>
          </div>
        ) : (
          <MarkdownDocument className="px-4 py-3 text-[14px]" onOpenLink={openExternal}>
            {file.content}
          </MarkdownDocument>
        )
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
