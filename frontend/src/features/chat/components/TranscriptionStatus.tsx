import { LoaderCircle, RotateCw } from 'lucide-react'
import type { ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import type { TranscriptionStep } from '../model/attachments'

/** What the user can do on the chip of an audio or a video (E17-13). */
export interface TranscriptionActions {
  onCancel: () => void
  onRetry: () => void
}

/**
 * The codes after which retrying the transcription can help: once a
 * provider is chosen in Settings › Transcription, a recording refused as
 * not configured is transcribed again (E38-16).
 */
const RETRYABLE = new Set(['transcription.unavailable', 'transcription.not_configured'])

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
  actions: TranscriptionActions
}

/**
 * The transcription on the chip of an audio or a video: its progress and
 * Cancel; once stopped, its message and Retry when retrying can help.
 */
export function TranscriptionStatus({ name, transcription, actions }: TranscriptionStatusProps) {
  const { t } = useTranslation()
  const retry = (
    <Action
      label={t('chat.attachments.transcription.retry')}
      name={t('chat.attachments.transcription.retryFile', { name })}
      icon={<RotateCw aria-hidden className="size-3" />}
      onClick={actions.onRetry}
    />
  )
  const cancel = (
    <Action
      label={t('chat.attachments.transcription.cancel')}
      name={t('chat.attachments.transcription.cancelFile', { name })}
      onClick={actions.onCancel}
    />
  )
  switch (transcription.step) {
    case 'done':
      return null
    case 'running':
      return (
        <Row>
          <Progress text={t('chat.attachments.transcription.running', { percent: transcription.percent })} />
          {cancel}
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
  }
}
