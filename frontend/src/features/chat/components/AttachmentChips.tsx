import { CircleAlert, LoaderCircle, TextCursorInput, TriangleAlert, X } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatBytes, formatDuration } from '@/shared/lib/format'
import { truncateMiddle } from '@/shared/lib/text'
import { Button } from '@/shared/ui/button'
import { attachmentUrl } from '../api/chat'
import { chipWarning, type Chip, type ChipWarning, type SpeechDownload } from '../model/attachments'
import { estimateKey } from '../model/useEstimate'
import type { Attachment, TextOverflow } from '../model/thread'
import { KIND_ICONS } from './kindIcons'
import { useTokenCount } from './MessageEstimate'
import { FOCUS_TARGET, OverflowAnnouncement, OverflowChoice } from './OverflowChoice'
import { SheetNotes } from './SheetNotes'
import { TranscriptionStatus } from './TranscriptionStatus'

/** Longest file name shown in a chip, cut in the middle. */
const NAME_MAX = 28

function Preview({ attachment }: { attachment: Attachment }) {
  if (attachment.kind === 'image') {
    // The bytes come from Kleia's local asset route, by id (E17-2).
    return (
      <img
        src={attachmentUrl(attachment.id, attachment.name)}
        alt=""
        draggable={false}
        className="size-7 flex-none rounded-sm border object-cover"
      />
    )
  }
  const Icon = KIND_ICONS[attachment.kind]
  return <Icon aria-hidden data-kind={attachment.kind} className="size-4 flex-none text-muted-foreground" />
}

function WarningText({ warning }: { warning: ChipWarning }) {
  const { t } = useTranslation()
  switch (warning.reason) {
    case 'noText':
      return t('chat.attachments.noText')
    case 'modelCannotRead':
      return t(`chat.attachments.modelCannotRead.${warning.kind}`)
  }
}

interface ChipFrameProps {
  name: string
  flagged: boolean
  busy?: boolean
  icon: ReactNode
  detail?: ReactNode
  /** The estimated tokens of the attachment (E17-15). */
  estimate?: string | undefined
  message?: ReactNode
  onRemove?: () => void
  /**
   * The step of the chip (a text over the budget): when it changes, the
   * focus moves to the control of the new step (FOCUS_TARGET), if it was in
   * the chip or on a control that went away.
   */
  phase?: string
  /** The Remove button is the control of this step. */
  focusRemove?: boolean
}

function useStepFocus(phase: string | undefined) {
  const item = useRef<HTMLLIElement>(null)
  const previous = useRef(phase)
  useEffect(() => {
    if (previous.current === phase) {
      return
    }
    previous.current = phase
    const li = item.current
    const active = document.activeElement
    if (li === null || (active !== null && active !== document.body && !li.contains(active))) {
      return
    }
    li.querySelector<HTMLElement>(`[${FOCUS_TARGET}]`)?.focus()
  }, [phase])
  return item
}

function ChipFrame({ name, flagged, busy = false, icon, detail, estimate, message, onRemove, phase, focusRemove = false }: ChipFrameProps) {
  const { t } = useTranslation()
  const item = useStepFocus(phase)
  // No label on the item: its name, size and message are read as they are.
  return (
    <li
      ref={item}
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
        {estimate !== undefined && <span className="font-mono text-[11px] text-muted-foreground">{estimate}</span>}
        {message !== undefined && <span className="text-primary">{message}</span>}
      </span>
      {onRemove !== undefined && (
        <Button
          variant="ghost"
          size="icon-sm"
          className="ml-auto size-6 flex-none"
          aria-label={t('chat.attachments.remove', { name })}
          {...(focusRemove ? { [FOCUS_TARGET]: '' } : {})}
          onClick={onRemove}
        >
          <X aria-hidden className="size-3.5" />
        </Button>
      )}
    </li>
  )
}

/** The size of a file, and its pages for a document, its lines for a text, its duration for an audio or a video. */
function useDetail(attachment: Attachment): string {
  const { t, i18n } = useTranslation()
  const size = formatBytes(attachment.size, i18n.language)
  if (attachment.durationSeconds !== undefined) {
    return `${size} · ${formatDuration(attachment.durationSeconds)}`
  }
  if (attachment.pages !== undefined) {
    return `${size} · ${t('chat.attachments.pages', { count: attachment.pages })}`
  }
  if (attachment.lines === undefined) {
    return size
  }
  const lines = t('chat.attachments.lines', {
    count: attachment.lines,
    lines: new Intl.NumberFormat(i18n.language).format(attachment.lines),
  })
  return `${size} · ${lines}`
}

/** What the user does on a chip, by its key. */
export interface ChipActions {
  onRemove: (key: string) => void
  onTruncate: (key: string, overflow: TextOverflow) => void
  onSummarize: (key: string, overflow: TextOverflow) => void
  onConfirmSummary: (key: string) => void
  onSummarizeWithSelected: (key: string) => void
  onCancelSummary: (key: string) => void
  /** A pasted text goes back into the field as text (E17-6). */
  onPasteAsText: (key: string) => void
  /** The transcription of an audio or a video (E17-13). */
  onCancelTranscription: (key: string) => void
  onRetryTranscription: (key: string) => void
  onDownloadSpeechModel: () => void
  onCancelSpeechModelDownload: () => void
}

/** The control of a pasted text's chip that types it back in. */
function PasteAsText({ name, onClick }: { name: string; onClick: () => void }) {
  const { t } = useTranslation()
  // The accessible name starts with the visible label.
  return (
    <span className="mt-1 flex">
      <Button
        variant="secondary"
        size="sm"
        className="h-6 px-2 text-[12px]"
        aria-label={t('chat.attachments.pasteAsTextFile', { name })}
        onClick={onClick}
      >
        <TextCursorInput aria-hidden className="size-3" />
        {t('chat.attachments.pasteAsText')}
      </Button>
    </span>
  )
}

interface ReadyChipProps {
  chip: Extract<Chip, { state: 'ready' }>
  reads: readonly string[] | undefined
  tokens: number | undefined
  speech: SpeechDownload
  actions: ChipActions
}

function ReadyChip({ chip, reads, tokens, speech, actions }: ReadyChipProps) {
  const { attachment, summary, key, transcription } = chip
  const warning = chipWarning(attachment, reads)
  const detail = useDetail(attachment)
  const tokenCount = useTokenCount()
  const remove = () => {
    actions.onRemove(key)
  }
  const { overflow } = attachment
  // The choices hold a Remove of their own.
  const choosing = overflow !== undefined && attachment.derived === undefined && (summary === undefined || summary.step === 'failed')
  let message: ReactNode
  if (warning !== undefined) {
    message = (
      <span role="status" className="flex items-center gap-1">
        <TriangleAlert aria-hidden className="size-3 flex-none" />
        <WarningText warning={warning} />
      </span>
    )
  } else if (overflow !== undefined) {
    message = (
      <OverflowChoice
        attachment={attachment}
        overflow={overflow}
        summary={summary}
        actions={{
          onRemove: remove,
          onTruncate: (o) => {
            actions.onTruncate(key, o)
          },
          onSummarize: (o) => {
            actions.onSummarize(key, o)
          },
          onConfirmSummary: () => {
            actions.onConfirmSummary(key)
          },
          onSummarizeWithSelected: () => {
            actions.onSummarizeWithSelected(key)
          },
          onCancelSummary: () => {
            actions.onCancelSummary(key)
          },
        }}
      />
    )
  }
  if (transcription !== undefined && transcription.step !== 'done') {
    message = (
      <TranscriptionStatus
        name={attachment.name}
        transcription={transcription}
        speech={speech}
        actions={{
          onCancel: () => {
            actions.onCancelTranscription(key)
          },
          onRetry: () => {
            actions.onRetryTranscription(key)
          },
          onDownload: actions.onDownloadSpeechModel,
          onCancelDownload: actions.onCancelSpeechModelDownload,
        }}
      />
    )
  }
  if (attachment.sheets !== undefined) {
    message = (
      <>
        {message}
        <SheetNotes sheets={attachment.sheets} />
      </>
    )
  }
  if (chip.pasted !== undefined) {
    message = (
      <>
        {message}
        <PasteAsText
          name={attachment.name}
          onClick={() => {
            actions.onPasteAsText(key)
          }}
        />
      </>
    )
  }
  const stopped = transcription?.step === 'failed' || transcription?.step === 'cancelled' || transcription?.step === 'modelMissing'
  const frame: ChipFrameProps = {
    name: attachment.name,
    flagged: warning !== undefined || choosing || stopped,
    busy: transcription?.step === 'running',
    icon: <Preview attachment={attachment} />,
    detail,
    estimate: tokens === undefined ? undefined : tokenCount(tokens),
    message,
  }
  if (overflow !== undefined) {
    frame.phase = attachment.derived !== undefined && summary === undefined ? 'decided' : (summary?.step ?? 'choices')
    frame.focusRemove = frame.phase === 'decided'
  }
  if (!choosing) {
    frame.onRemove = remove
  }
  return <ChipFrame {...frame} />
}

interface ChipItemProps {
  chip: Chip
  reads: readonly string[] | undefined
  estimates: ReadonlyMap<string, number>
  speech: SpeechDownload
  actions: ChipActions
}

function ChipItem({ chip, reads, estimates, speech, actions }: ChipItemProps) {
  const onRemove = () => {
    actions.onRemove(chip.key)
  }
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
    case 'ready':
      return (
        <ReadyChip
          chip={chip}
          reads={reads}
          tokens={estimates.get(estimateKey(chip.attachment.id, chip.attachment.name))}
          speech={speech}
          actions={actions}
        />
      )
  }
}

export interface AttachmentChipsProps {
  chips: readonly Chip[]
  /** Kinds the selected model reads natively; undefined: unknown. */
  reads: readonly string[] | undefined
  /** The estimated tokens of the attachments, by estimateKey (E17-15); none while unknown. */
  estimates?: ReadonlyMap<string, number>
  /** The download of the speech model, for the chips waiting for it (E17-13). */
  speech?: SpeechDownload
  actions: ChipActions
}

const NO_ESTIMATES: ReadonlyMap<string, number> = new Map()
const IDLE: SpeechDownload = { state: 'idle' }

/**
 * The files of the message being written, above the text field: they wrap,
 * then scroll. A polite live region, always mounted, announces the files
 * being attached; a refusal is announced by its chip's alert.
 */
export function AttachmentChips({ chips, reads, estimates = NO_ESTIMATES, speech = IDLE, actions }: AttachmentChipsProps) {
  const { t } = useTranslation()
  const loading = chips.filter((c) => c.state === 'loading').length
  return (
    <>
      <span aria-live="polite" aria-atomic className="sr-only">
        {loading > 0 ? t('chat.attachments.attaching', { count: loading }) : <OverflowAnnouncement chips={chips} />}
      </span>
      {chips.length > 0 && (
        <ul
          aria-label={t('chat.attachments.list')}
          className="flex max-h-[136px] flex-wrap gap-1.5 overflow-y-auto border-b p-2"
        >
          {chips.map((chip) => (
            <ChipItem key={chip.key} chip={chip} reads={reads} estimates={estimates} speech={speech} actions={actions} />
          ))}
        </ul>
      )}
    </>
  )
}
