import { Download, LoaderCircle, RotateCw } from 'lucide-react'
import type { ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import type { SpeechDownload, TranscriptionStep } from '../model/attachments'

/** What the user can do on the chip of an audio or a video (E17-13). */
export interface TranscriptionActions {
  onCancel: () => void
  onRetry: () => void
  onDownload: () => void
  onCancelDownload: () => void
}

/** The codes after which retrying the transcription can help. */
const RETRYABLE = new Set(['transcription.unavailable'])

interface ActionProps {
  label: string
  name: string
  icon?: ReactNode
  onClick: () => void
}

function Action({ label, name, icon, onClick }: ActionProps) {
  // The accessible name starts with the visible label.
  return (
    <Button variant="secondary" size="sm" className="h-6 px-2 text-[12px]" aria-label={name} onClick={onClick}>
      {icon}
      {label}
    </Button>
  )
}

function Row({ children }: { children: ReactNode }) {
  return <span className="mt-1 flex flex-wrap items-center gap-1">{children}</span>
}

function Progress({ text }: { text: string }) {
  return (
    <span role="status" className="flex items-center gap-1 text-muted-foreground">
      <LoaderCircle aria-hidden className="size-3 flex-none animate-spin" />
      {text}
    </span>
  )
}

interface TranscriptionStatusProps {
  name: string
  transcription: TranscriptionStep
  speech: SpeechDownload
  actions: TranscriptionActions
}

/**
 * The transcription on the chip of an audio or a video: its progress and
 * Cancel; once stopped, its message and Retry when retrying can help;
 * without the speech model, its download (the size still to download),
 * shared by every chip waiting for it, with its progress and Cancel.
 */
export function TranscriptionStatus({ name, transcription, speech, actions }: TranscriptionStatusProps) {
  const { t, i18n } = useTranslation()
  const retry = (
    <Action
      label={t('chat.attachments.transcription.retry')}
      name={t('chat.attachments.transcription.retryFile', { name })}
      icon={<RotateCw aria-hidden className="size-3" />}
      onClick={actions.onRetry}
    />
  )
  const cancel = (onClick: () => void) => (
    <Action label={t('chat.attachments.transcription.cancel')} name={t('chat.attachments.transcription.cancelFile', { name })} onClick={onClick} />
  )
  switch (transcription.step) {
    case 'done':
      return null
    case 'running':
      return (
        <Row>
          <Progress text={t('chat.attachments.transcription.running', { percent: transcription.percent })} />
          {cancel(actions.onCancel)}
        </Row>
      )
    case 'cancelled':
      return (
        <Row>
          <span className="text-muted-foreground">{t('chat.attachments.transcription.cancelled')}</span>
          {retry}
        </Row>
      )
    case 'failed':
      return (
        <Row>
          <ErrorMessage error={transcription.error} />
          {RETRYABLE.has(transcription.error.code) && retry}
        </Row>
      )
    case 'modelMissing':
      break
  }
  switch (speech.state) {
    case 'running':
      return (
        <Row>
          <Progress text={t('chat.attachments.transcription.downloading', { percent: speech.percent })} />
          {cancel(actions.onCancelDownload)}
        </Row>
      )
    case 'failed':
      return (
        <Row>
          <ErrorMessage error={speech.error} />
          <Action
            label={t('chat.attachments.transcription.retry')}
            name={t('chat.attachments.transcription.retryDownload', { name })}
            icon={<RotateCw aria-hidden className="size-3" />}
            onClick={actions.onDownload}
          />
        </Row>
      )
    case 'idle': {
      const size = formatBytes(transcription.size, i18n.language, { binary: true })
      return (
        <Row>
          <Action
            label={t('chat.attachments.transcription.download', { size })}
            name={t('chat.attachments.transcription.downloadFile', { size, name })}
            icon={<Download aria-hidden className="size-3" />}
            onClick={actions.onDownload}
          />
        </Row>
      )
    }
  }
}
