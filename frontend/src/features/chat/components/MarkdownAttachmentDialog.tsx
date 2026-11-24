import { useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Dialog, DialogContent, DialogTitle } from '@/shared/ui/dialog'
import { MarkdownDocument } from '@/shared/ui/markdown'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import { openExternal, readAttachmentText } from '../api/chat'
import type { Attachment } from '../model/thread'

/** Whether an attachment is a Markdown text file Kleia can render. */
export function isMarkdownAttachment(attachment: Attachment): boolean {
  return attachment.kind === 'text' && /\.(md|mdx|markdown)$/i.test(attachment.name)
}

type State = { kind: 'loading' } | { kind: 'loaded'; text: string } | { kind: 'failed'; error: unknown }

export interface MarkdownAttachmentDialogProps {
  /** The attachment read; undefined: closed. */
  attachment: Attachment | undefined
  onClose: () => void
}

function Content({ attachment }: { attachment: Attachment }) {
  const { t } = useTranslation()
  const [state, setState] = useState<State>({ kind: 'loading' })
  const [view, setView] = useState<'rendered' | 'source'>('rendered')
  useEffect(() => {
    let live = true
    readAttachmentText(attachment.id).then(
      (text) => {
        if (live) {
          setState({ kind: 'loaded', text })
        }
      },
      (error: unknown) => {
        if (live) {
          setState({ kind: 'failed', error })
        }
      },
    )
    return () => {
      live = false
    }
  }, [attachment.id])

  return (
    <>
      <div className="flex items-center gap-3 pr-10">
        <DialogTitle className="min-w-0 flex-1 truncate text-[14px]" title={attachment.name}>
          {attachment.name}
        </DialogTitle>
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
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {state.kind === 'loading' && (
          <p role="status" className="text-muted-foreground">
            {t('chat.attachments.reading', { name: attachment.name })}
          </p>
        )}
        {state.kind === 'failed' && (
          <p className="text-primary">
            <ErrorMessage error={state.error} />
          </p>
        )}
        {state.kind === 'loaded' &&
          (view === 'rendered' ? (
            <MarkdownDocument className="text-[14px]" onOpenLink={openExternal}>
              {state.text}
            </MarkdownDocument>
          ) : (
            <pre className="m-0 font-mono text-[12px] whitespace-pre-wrap break-words">{state.text}</pre>
          ))}
      </div>
    </>
  )
}

/** A Markdown attachment read in the app: rendered by the shared reader, or as its source. */
export function MarkdownAttachmentDialog({ attachment, onClose }: MarkdownAttachmentDialogProps) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={attachment !== undefined}
      onOpenChange={(open) => {
        if (!open) {
          onClose()
        }
      }}
    >
      {attachment !== undefined && (
        <DialogContent
          aria-describedby={undefined}
          closeLabel={t('chat.attachments.lightbox.close')}
          className="h-[min(80vh,760px)] gap-3 p-5 sm:max-w-[min(92vw,960px)]"
          onEscapeKeyDown={(event) => {
            // Esc in the find bar closes the bar, not the dialog.
            if (event.target instanceof Element && event.target.closest('.md-find') !== null) {
              event.preventDefault()
            }
          }}
        >
          <Content key={attachment.id} attachment={attachment} />
        </DialogContent>
      )}
    </Dialog>
  )
}
