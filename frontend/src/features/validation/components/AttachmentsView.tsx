import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Checkbox } from '@/shared/ui/checkbox'
import { keptFiles, limitInFileBytes, nearLimit, totalSize, type Attachments } from '../model/attachments'

export interface AttachmentsViewProps {
  attachments: Attachments
  /** The indexes the user unchecked: those files are not sent. */
  removed: ReadonlySet<number>
  /** The account's limit on the encoded attachments, when the approval tells it. */
  limit: number | undefined
  onToggle: (index: number, checked: boolean) => void
}

/**
 * The attachments of an email draft (E46-3), as FilesView lists files: each
 * file checked to be sent, by name, size and full path; unchecking removes
 * it. No way to add a file or change a path. The total of the files kept,
 * and a warning near the account's limit.
 */
export function AttachmentsView({ attachments, removed, limit, onToggle }: AttachmentsViewProps) {
  const { t, i18n } = useTranslation()
  const bytes = (n: number) => formatBytes(n, i18n.language, { binary: true })
  const kept = keptFiles(attachments, removed)
  // Without every size (a read-only list Prepare did not resolve), no total.
  const total = totalSize(kept)
  return (
    <fieldset className="border-t">
      <legend className="sr-only">{t('validation.attachments.title')}</legend>
      <div className="flex items-center gap-2 border-b px-3 py-1.5 text-[12px] text-muted-foreground">
        <span aria-hidden className="font-medium text-foreground">
          {t('validation.attachments.title')}
        </span>
        {attachments.editable && <span>{t('validation.attachments.hint')}</span>}
      </div>
      <ul className="max-h-48 overflow-y-auto">
        {attachments.files.map((f) => (
          <li key={f.index} className="flex items-start gap-2.5 px-3 py-1.5">
            <Checkbox
              aria-label={f.name}
              className="mt-0.5"
              checked={!removed.has(f.index)}
              disabled={!attachments.editable}
              onCheckedChange={(checked) => {
                onToggle(f.index, checked === true)
              }}
            />
            <div className="flex min-w-0 flex-1 flex-col">
              <div className="flex items-baseline gap-2">
                <span className="min-w-0 flex-1 truncate text-[13px]">{f.name}</span>
                {f.size !== undefined && (
                  <span className="font-mono text-[12px] text-muted-foreground">{bytes(f.size)}</span>
                )}
              </div>
              <span className="truncate font-mono text-[11px] text-muted-foreground" title={f.path}>
                {f.path}
              </span>
            </div>
          </li>
        ))}
      </ul>
      {kept.length > 0 && total !== undefined && (
        <div className="flex flex-col gap-0.5 border-t px-3 py-1.5 text-[11px]">
          <span className="text-muted-foreground">
            {t('validation.attachments.total', { count: kept.length, size: bytes(total) })}
          </span>
          {limit !== undefined && nearLimit(kept, limit) && (
            <span className="font-medium text-primary">
              {t('validation.attachments.nearLimit', { limit: bytes(limitInFileBytes(limit)) })}
            </span>
          )}
        </div>
      )}
    </fieldset>
  )
}
