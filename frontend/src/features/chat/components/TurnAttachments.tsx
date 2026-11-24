import { FileText, ImageOff } from 'lucide-react'
import { useState } from 'react'
import { ErrorMessage, toAppError, type AppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatBytes, formatDuration } from '@/shared/lib/format'
import { truncateMiddle } from '@/shared/lib/text'
import { Button } from '@/shared/ui/button'
import { attachmentUrl, openAttachment, saveAttachment } from '../api/chat'
import type { Attachment } from '../model/thread'
import { AttachmentLightbox } from './AttachmentLightbox'
import { KIND_ICONS } from './kindIcons'
import { isMarkdownAttachment, MarkdownAttachmentDialog } from './MarkdownAttachmentDialog'
import { DerivedNotice } from './OverflowChoice'
import { SheetNotes } from './SheetNotes'
import { TranscriptDialog } from './TranscriptDialog'

/** Longest file name shown on a card, cut in the middle. */
const NAME_MAX = 48

function Unavailable({ name }: { name: string }) {
  const { t } = useTranslation()
  return (
    <div
      title={name}
      className="flex h-24 flex-col items-center justify-center gap-1 rounded-md border bg-background px-2 text-center text-[12px] text-muted-foreground"
    >
      <ImageOff aria-hidden className="size-4" />
      <span>{t('chat.attachments.unavailable')}</span>
      <span className="max-w-full truncate">{truncateMiddle(name, 20)}</span>
    </div>
  )
}

type Action = (conversationId: string, id: string) => Promise<void>

interface FileCardProps {
  attachment: Attachment
  onAction: (action: Action) => void
  /** Shows the transcript of an audio or a video (E17-13). */
  onShowTranscript: () => void
  /** Reads a Markdown file in the app, rendered. */
  onRead: () => void
}

function FileCard({ attachment, onAction, onShowTranscript, onRead }: FileCardProps) {
  const { t, i18n } = useTranslation()
  const Icon = KIND_ICONS[attachment.kind]
  const details = attachment.available
    ? [
        formatBytes(attachment.size, i18n.language),
        attachment.pages === undefined ? undefined : t('chat.attachments.pages', { count: attachment.pages }),
        attachment.durationSeconds === undefined ? undefined : formatDuration(attachment.durationSeconds),
        attachment.lines === undefined
          ? undefined
          : t('chat.attachments.lines', {
              count: attachment.lines,
              lines: new Intl.NumberFormat(i18n.language).format(attachment.lines),
            }),
      ].filter((d) => d !== undefined)
    : [t('chat.attachments.unavailable')]
  // Same frame as a tool block: 1px border, 8px corners.
  return (
    <li className="flex min-w-0 items-center gap-2.5 rounded-md border bg-background py-1.5 pr-1.5 pl-2.5 text-[13px]">
      <Icon aria-hidden data-kind={attachment.kind} className="size-4 flex-none text-muted-foreground" />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate font-medium" title={attachment.name}>
          {truncateMiddle(attachment.name, NAME_MAX)}
        </span>
        <span className="text-[12px] text-muted-foreground">{details.join(' · ')}</span>
        {attachment.derived !== undefined && (
          <span className="text-[12px] text-primary">
            <DerivedNotice attachment={attachment} />
          </span>
        )}
        <SheetNotes sheets={attachment.sheets} />
      </span>
      {(attachment.kind === 'audio' || attachment.kind === 'video') && attachment.available && (
        <Button
          variant="ghost"
          size="sm"
          aria-label={t('chat.attachments.transcript.showFile', { name: attachment.name })}
          onClick={onShowTranscript}
        >
          <FileText aria-hidden className="size-3.5" />
          {t('chat.attachments.transcript.show')}
        </Button>
      )}
      {isMarkdownAttachment(attachment) && attachment.available && (
        <Button
          variant="ghost"
          size="sm"
          aria-label={t('chat.attachments.readFile', { name: attachment.name })}
          onClick={onRead}
        >
          {t('chat.attachments.read')}
        </Button>
      )}
      <Button
        variant="ghost"
        size="sm"
        disabled={!attachment.available}
        aria-label={t('chat.attachments.openFile', { name: attachment.name })}
        onClick={() => {
          onAction(openAttachment)
        }}
      >
        {t('chat.attachments.open')}
      </Button>
      <Button
        variant="ghost"
        size="sm"
        disabled={!attachment.available}
        aria-label={t('chat.attachments.saveFile', { name: attachment.name })}
        onClick={() => {
          onAction(saveAttachment)
        }}
      >
        {t('chat.attachments.saveAs')}
      </Button>
    </li>
  )
}

/**
 * The attachments of a user turn, above its text: the images as a grid of
 * thumbnails that open the lightbox, the other files as cards with Open and
 * Save as. An attachment whose bytes are gone (or whose image does not load)
 * reads "File no longer available".
 */
export interface TurnAttachmentsProps {
  /** The conversation of the turn: an attachment is looked up there. */
  conversationId: string
  attachments: readonly Attachment[]
}

export function TurnAttachments({ conversationId, attachments }: TurnAttachmentsProps) {
  const { t } = useTranslation()
  const [broken, setBroken] = useState<ReadonlySet<string>>(new Set())
  const [viewing, setViewing] = useState<number | undefined>()
  const [failure, setFailure] = useState<AppError | undefined>()
  const [transcript, setTranscript] = useState<Attachment | undefined>()
  const [reading, setReading] = useState<Attachment | undefined>()
  const images = attachments.filter((a) => a.kind === 'image')
  // The lightbox goes through the images whose bytes are stored.
  const shown = images.filter((a) => a.available)
  const files = attachments.filter((a) => a.kind !== 'image')
  const markBroken = (id: string) => {
    setBroken((prev) => new Set(prev).add(id))
  }
  const act = (id: string) => (action: Action) => {
    setFailure(undefined)
    action(conversationId, id).catch((error: unknown) => {
      setFailure(toAppError(error))
    })
  }

  return (
    <div className="flex flex-col gap-1.5">
      {images.length > 0 && (
        <ul
          aria-label={t('chat.attachments.images')}
          className="grid max-h-[204px] grid-cols-[repeat(auto-fill,minmax(96px,1fr))] gap-1.5 overflow-y-auto"
        >
          {images.map((image, position) => {
            const index = shown.indexOf(image)
            return (
              // The same bytes may be attached twice: the position keeps keys apart.
              <li key={`${String(position)}-${image.id}`} className="min-w-0">
                {index < 0 || broken.has(image.id) ? (
                  <Unavailable name={image.name} />
                ) : (
                  <button
                    type="button"
                    aria-label={t('chat.attachments.openImage', { name: image.name })}
                    className="block w-full cursor-zoom-in rounded-md focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                    onClick={() => {
                      setViewing(index)
                    }}
                  >
                    <img
                      src={attachmentUrl(image.id, image.name)}
                      alt=""
                      loading="lazy"
                      // Dragged, an image would carry "Files" and show the drop overlay.
                      draggable={false}
                      className="h-24 w-full rounded-md border object-cover"
                      onError={() => {
                        markBroken(image.id)
                      }}
                    />
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {files.length > 0 && (
        <ul aria-label={t('chat.attachments.files')} className="flex flex-col gap-1.5">
          {files.map((file, position) => (
            <FileCard
              key={`${String(position)}-${file.id}`}
              attachment={file}
              onAction={act(file.id)}
              onShowTranscript={() => {
                setTranscript(file)
              }}
              onRead={() => {
                setReading(file)
              }}
            />
          ))}
        </ul>
      )}
      {failure !== undefined && (
        <p className="text-[13px] text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      <AttachmentLightbox images={shown} index={viewing} onIndex={setViewing} onBroken={markBroken} broken={broken} />
      <MarkdownAttachmentDialog
        attachment={reading}
        onClose={() => {
          setReading(undefined)
        }}
      />
      <TranscriptDialog
        conversationId={conversationId}
        attachment={transcript}
        onClose={() => {
          setTranscript(undefined)
        }}
      />
    </div>
  )
}
