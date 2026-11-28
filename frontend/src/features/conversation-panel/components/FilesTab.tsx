import { FileText, FileX, Paperclip } from 'lucide-react'
import { useCallback, useEffect } from 'react'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Badge } from '@/shared/ui/badge'
import { conversationFiles, onConversationChanged } from '../api/conversationPanel'
import { useLoaded } from '../model/useLoaded'
import { Failure } from './Failure'

function baseName(path: string): string {
  return path.slice(path.lastIndexOf('/') + 1) || path
}

function folderOf(path: string): string {
  const i = path.lastIndexOf('/')
  return i > 0 ? path.slice(0, i) : ''
}

export interface FilesTabProps {
  conversationId: string
  onOpenFile: (path: string) => void
}

/**
 * The files the assistant created or moved in the conversation, then its
 * attachments (E26-7). A file still there opens in the preview; a missing
 * one is only listed.
 */
export function FilesTab({ conversationId, onOpenFile }: FilesTabProps) {
  const { t, i18n } = useTranslation()
  const load = useCallback(() => conversationFiles(conversationId), [conversationId])
  const { data, error, reload } = useLoaded(load)
  useEffect(() => onConversationChanged(reload), [reload])

  if (data === undefined) {
    return error === undefined ? (
      <p className="text-muted-foreground">{t('conversationPanel.loading')}</p>
    ) : (
      <Failure error={error} />
    )
  }
  return (
    <div className="flex flex-col gap-5">
      <section aria-labelledby="conversation-files-written" className="flex flex-col gap-1.5">
        <h3 id="conversation-files-written" className="text-[13px] font-semibold">
          {t('conversationPanel.files.written')}
        </h3>
        {data.files.length === 0 ? (
          <p className="text-[13px] text-muted-foreground">{t('conversationPanel.files.noWritten')}</p>
        ) : (
          <ul className="flex flex-col">
            {data.files.map((file) => (
              <li key={file.path} aria-label={baseName(file.path)}>
                {file.exists ? (
                  <button
                    type="button"
                    className="flex w-full cursor-pointer items-start gap-2 rounded-md px-2 py-1.5 text-left hover:bg-accent"
                    aria-label={t('conversationPanel.files.open', { name: baseName(file.path) })}
                    onClick={() => {
                      onOpenFile(file.path)
                    }}
                  >
                    <FileText aria-hidden className="mt-0.5 size-4 flex-none text-muted-foreground" />
                    <span className="min-w-0">
                      <span className="block truncate text-[13px]">{baseName(file.path)}</span>
                      <span className="block truncate text-[12px] text-muted-foreground">{folderOf(file.path)}</span>
                    </span>
                  </button>
                ) : (
                  <div className="flex items-start gap-2 px-2 py-1.5" title={t('conversationPanel.files.missingHint')}>
                    <FileX aria-hidden className="mt-0.5 size-4 flex-none text-muted-foreground" />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[13px] text-muted-foreground line-through">
                        {baseName(file.path)}
                      </span>
                      <span className="block truncate text-[12px] text-muted-foreground">{folderOf(file.path)}</span>
                    </span>
                    <Badge variant="outline">{t('conversationPanel.files.missing')}</Badge>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
      <section aria-labelledby="conversation-files-attachments" className="flex flex-col gap-1.5">
        <h3 id="conversation-files-attachments" className="text-[13px] font-semibold">
          {t('conversationPanel.files.attachments')}
        </h3>
        {data.attachments.length === 0 ? (
          <p className="text-[13px] text-muted-foreground">{t('conversationPanel.files.noAttachments')}</p>
        ) : (
          <ul className="flex flex-col">
            {data.attachments.map((attachment) => (
              <li key={attachment.id} aria-label={attachment.name} className="flex items-center gap-2 px-2 py-1.5">
                <Paperclip aria-hidden className="size-4 flex-none text-muted-foreground" />
                <span className="min-w-0 flex-1 truncate text-[13px]">{attachment.name}</span>
                <span className="text-[12px] text-muted-foreground">{formatBytes(attachment.size, i18n.language)}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <Failure error={error} />
    </div>
  )
}
