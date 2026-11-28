import { LoaderCircle } from 'lucide-react'
import { useEffect, useState } from 'react'
import { ErrorMessage, toAppError, type AppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatDuration } from '@/shared/lib/format'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { attachmentTranscript, type Transcript } from '../api/transcription'
import type { Attachment } from '../model/thread'

/** A time of a transcript, as the model reads it: "[00:02:05]". */
function clock(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds))
  const pad = (n: number) => String(n).padStart(2, '0')
  return `[${pad(Math.floor(total / 3600))}:${pad(Math.floor((total % 3600) / 60))}:${pad(total % 60)}]`
}

type Loaded = { state: 'loading' } | { state: 'ready'; transcript: Transcript } | { state: 'failed'; error: AppError }

export interface TranscriptDialogProps {
  conversationId: string
  /** The audio or video whose transcript is shown; undefined: closed. */
  attachment: Attachment | undefined
  onClose: () => void
}

/**
 * The stored transcript of an audio or a video of the thread (E17-13),
 * read-only: titled with the file name and its duration, one timestamped
 * line per segment, scrollable.
 */
export function TranscriptDialog({ conversationId, attachment, onClose }: TranscriptDialogProps) {
  const { t } = useTranslation()
  // What was loaded, for the attachment it was loaded for: another one is
  // loading until its own answer comes.
  const [result, setResult] = useState<{ id: string; loaded: Loaded } | undefined>(undefined)
  const id = attachment?.id
  useEffect(() => {
    if (id === undefined) {
      return
    }
    let current = true
    attachmentTranscript(conversationId, id)
      .then((transcript) => {
        if (current) {
          setResult({ id, loaded: { state: 'ready', transcript } })
        }
      })
      .catch((error: unknown) => {
        if (current) {
          setResult({ id, loaded: { state: 'failed', error: toAppError(error) } })
        }
      })
    return () => {
      current = false
    }
  }, [conversationId, id])
  const loaded: Loaded = result !== undefined && result.id === id ? result.loaded : { state: 'loading' }

  const seconds = loaded.state === 'ready' ? loaded.transcript.durationSeconds : attachment?.durationSeconds
  return (
    <Dialog
      open={attachment !== undefined}
      onOpenChange={(open) => {
        if (!open) {
          onClose()
        }
      }}
    >
      <DialogContent
        aria-describedby={undefined}
        closeLabel={t('chat.attachments.transcript.close')}
        className="sm:max-w-xl"
      >
        <DialogHeader className="border-b px-4 py-3 pr-12">
          <DialogTitle className="flex min-w-0 items-baseline gap-2 text-[14px]">
            <span className="truncate">{attachment?.name}</span>
            {seconds !== undefined && (
              <span className="flex-none font-normal text-muted-foreground">{formatDuration(seconds)}</span>
            )}
          </DialogTitle>
        </DialogHeader>
        <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3 text-[13px]">
          {loaded.state === 'loading' && (
            <span role="status" className="flex items-center gap-1.5 text-muted-foreground">
              <LoaderCircle aria-hidden className="size-3.5 animate-spin" />
              {t('chat.attachments.transcript.loading')}
            </span>
          )}
          {loaded.state === 'failed' && <ErrorMessage error={loaded.error} />}
          {loaded.state === 'ready' &&
            (loaded.transcript.segments.length === 0 ? (
              <p className="text-muted-foreground">{t('chat.attachments.transcript.empty')}</p>
            ) : (
              <ol className="flex flex-col gap-1">
                {loaded.transcript.segments.map((segment, i) => (
                  // One line as the model reads it: "[00:00:02] Let us begin".
                  <li key={i} className="whitespace-pre-wrap">
                    {`${clock(segment.start)} ${segment.text}`}
                  </li>
                ))}
              </ol>
            ))}
        </div>
      </DialogContent>
    </Dialog>
  )
}
