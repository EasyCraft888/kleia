import {
  CircleAlert,
  File,
  FileAudio,
  FileImage,
  FileText,
  FileType2,
  FileVideo,
  LoaderCircle,
  TriangleAlert,
  X,
  type LucideIcon,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatBytes } from '@/shared/lib/format'
import { truncateMiddle } from '@/shared/lib/text'
import { Button } from '@/shared/ui/button'
import { attachmentUrl } from '../api/chat'
import { chipWarning, type Chip, type ChipWarning } from '../model/attachments'
import type { Attachment, AttachmentKind } from '../model/thread'

/** Longest file name shown in a chip, cut in the middle. */
const NAME_MAX = 28

const KIND_ICONS: Record<AttachmentKind, LucideIcon> = {
  image: FileImage,
  text: FileText,
  pdf: FileType2,
  office: File,
  audio: FileAudio,
  video: FileVideo,
}

function Preview({ attachment }: { attachment: Attachment }) {
  if (attachment.kind === 'image') {
    // The bytes come from Kleia's local asset route, by id (E17-2).
    return (
      <img
        src={attachmentUrl(attachment.id, attachment.name)}
        alt=""
        className="size-7 flex-none rounded-sm border object-cover"
      />
    )
  }
  const Icon = KIND_ICONS[attachment.kind]
  return <Icon aria-hidden data-kind={attachment.kind} className="size-4 flex-none text-muted-foreground" />
}

function WarningText({ warning }: { warning: ChipWarning }) {
  const { t } = useTranslation()
  return warning.reason === 'notSendable'
    ? t('chat.attachments.notSendable')
    : t(`chat.attachments.modelCannotRead.${warning.kind}`)
}

interface ChipFrameProps {
  name: string
  flagged: boolean
  busy?: boolean
  icon: ReactNode
  detail?: ReactNode
  message?: ReactNode
  onRemove?: () => void
}

function ChipFrame({ name, flagged, busy = false, icon, detail, message, onRemove }: ChipFrameProps) {
  const { t } = useTranslation()
  // No label on the item: its name, size and message are read as they are.
  return (
    <li
      aria-busy={busy}
      className={cn(
        'flex max-w-[280px] min-w-0 items-center gap-2 rounded-md border bg-background py-1 pr-1 pl-1.5 text-[12px]',
        flagged && 'border-primary',
      )}
    >
      {icon}
      <span className="flex min-w-0 flex-col">
        <span className="flex min-w-0 items-baseline gap-1.5">
          <span className="truncate font-medium" title={name}>
            {truncateMiddle(name, NAME_MAX)}
          </span>
          {detail !== undefined && <span className="flex-none text-muted-foreground">{detail}</span>}
        </span>
        {message !== undefined && <span className="text-primary">{message}</span>}
      </span>
      {onRemove !== undefined && (
        <Button
          variant="ghost"
          size="icon-sm"
          className="ml-auto size-6 flex-none"
          aria-label={t('chat.attachments.remove', { name })}
          onClick={onRemove}
        >
          <X aria-hidden className="size-3.5" />
        </Button>
      )}
    </li>
  )
}

function ChipItem({ chip, reads, onRemove }: { chip: Chip; reads: readonly string[] | undefined; onRemove: () => void }) {
  const { i18n } = useTranslation()
  switch (chip.state) {
    case 'loading':
      return (
        <ChipFrame
          name={chip.name}
          flagged={false}
          busy
          icon={<LoaderCircle aria-hidden className="size-4 flex-none animate-spin text-muted-foreground" />}
        />
      )
    case 'error':
      return (
        <ChipFrame
          name={chip.name}
          flagged
          icon={<CircleAlert aria-hidden className="size-4 flex-none text-primary" />}
          message={<ErrorMessage error={chip.error} />}
          onRemove={onRemove}
        />
      )
    case 'ready': {
      const { attachment } = chip
      const warning = chipWarning(attachment, reads)
      return (
        <ChipFrame
          name={attachment.name}
          flagged={warning !== undefined}
          icon={<Preview attachment={attachment} />}
          detail={formatBytes(attachment.size, i18n.language)}
          message={
            warning === undefined ? undefined : (
              <span role="status" className="flex items-center gap-1">
                <TriangleAlert aria-hidden className="size-3 flex-none" />
                <WarningText warning={warning} />
              </span>
            )
          }
          onRemove={onRemove}
        />
      )
    }
  }
}

export interface AttachmentChipsProps {
  chips: readonly Chip[]
  /** Kinds the selected model reads natively; undefined: unknown. */
  reads: readonly string[] | undefined
  onRemove: (key: string) => void
}

/**
 * The files of the message being written, above the text field: they wrap,
 * then scroll. A polite live region, always mounted, announces the files
 * being attached; a refusal is announced by its chip's alert.
 */
export function AttachmentChips({ chips, reads, onRemove }: AttachmentChipsProps) {
  const { t } = useTranslation()
  const loading = chips.filter((c) => c.state === 'loading').length
  return (
    <>
      <span aria-live="polite" aria-atomic className="sr-only">
        {loading > 0 ? t('chat.attachments.attaching', { count: loading }) : ''}
      </span>
      {chips.length > 0 && (
        <ul
          aria-label={t('chat.attachments.list')}
          className="flex max-h-[136px] flex-wrap gap-1.5 overflow-y-auto border-b p-2"
        >
          {chips.map((chip) => (
            <ChipItem
              key={chip.key}
              chip={chip}
              reads={reads}
              onRemove={() => {
                onRemove(chip.key)
              }}
            />
          ))}
        </ul>
      )}
    </>
  )
}
