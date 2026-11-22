import { Download, LoaderCircle, Square } from 'lucide-react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { platform } from '../api/dictation'
import type { SpeechDownload } from '../model/attachments'
import { formatElapsed, type MicrophoneProblem } from '../model/dictation'
import type { Dictation } from '../model/useDictation'

interface DictationStatusProps {
  dictation: Dictation
  /** The download of the speech model, shared with the chips (E17-13). */
  speech: SpeechDownload
  onDownload: () => void
}

const MICROPHONE_KEYS = {
  missing: 'chat.dictation.microphone.missing',
  busy: 'chat.dictation.microphone.busy',
  failed: 'chat.dictation.microphone.failed',
} as const

function useMicrophoneText(): (problem: MicrophoneProblem) => string {
  const { t } = useTranslation()
  return (problem) => {
    if (problem !== 'denied') {
      return t(MICROPHONE_KEYS[problem])
    }
    switch (platform()) {
      case 'mac':
        return t('chat.dictation.microphone.deniedMac')
      case 'windows':
        return t('chat.dictation.microphone.deniedWindows')
      default:
        return t('chat.dictation.microphone.deniedOther')
    }
  }
}

const ROW = 'flex flex-wrap items-center gap-2 px-3 pt-2 text-[12px]'

/**
 * The dictation in the composer (E17-14): the recording, its elapsed time
 * and its Stop; the transcription and its Cancel; the download of the
 * speech model when it is missing; then what the last dictation tells.
 */
export function DictationStatus({ dictation, speech, onDownload }: DictationStatusProps) {
  const { t, i18n } = useTranslation()
  const microphone = useMicrophoneText()
  const { state, message } = dictation
  switch (state.step) {
    case 'recording':
      return (
        <div className={ROW}>
          <span aria-hidden className="size-2 animate-pulse rounded-full bg-primary" />
          <span className="text-foreground">{t('chat.dictation.recording')}</span>
          <span role="timer" className="font-mono text-muted-foreground tabular-nums">
            {formatElapsed(state.elapsed)}
          </span>
          <Button size="sm" className="ml-auto h-6 px-2 text-[12px]" aria-label={t('chat.dictation.stop')} aria-keyshortcuts="Escape" onClick={dictation.stop}>
            <Square aria-hidden className="size-3" />
            {t('chat.dictation.stopShort')}
          </Button>
        </div>
      )
    case 'transcribing':
      return (
        <div className={ROW}>
          <span role="status" className="flex items-center gap-1 text-muted-foreground">
            <LoaderCircle aria-hidden className="size-3 animate-spin" />
            {t('chat.dictation.transcribing')}
          </span>
          <Button
            variant="secondary"
            size="sm"
            className="ml-auto h-6 px-2 text-[12px]"
            aria-label={t('chat.dictation.cancelName')}
            aria-keyshortcuts="Escape"
            onClick={dictation.cancel}
          >
            {t('chat.dictation.cancel')}
          </Button>
        </div>
      )
    case 'modelMissing':
      return (
        <div className={ROW}>
          {speech.state === 'running' ? (
            <span role="status" className="flex items-center gap-1 text-muted-foreground">
              <LoaderCircle aria-hidden className="size-3 animate-spin" />
              {t('chat.attachments.transcription.downloading', { percent: speech.percent })}
            </span>
          ) : (
            <>
              {speech.state === 'failed' && <ErrorMessage error={speech.error} />}
              <Button
                variant="secondary"
                size="sm"
                className="h-6 px-2 text-[12px]"
                aria-label={t('chat.dictation.download', { size: formatBytes(state.size, i18n.language, { binary: true }) })}
                onClick={onDownload}
              >
                <Download aria-hidden className="size-3" />
                {t('chat.attachments.transcription.download', { size: formatBytes(state.size, i18n.language, { binary: true }) })}
              </Button>
            </>
          )}
        </div>
      )
    case 'idle':
    case 'starting':
      break
  }
  if (message === undefined) {
    return null
  }
  switch (message.kind) {
    case 'silence':
      return (
        <p role="status" className={`${ROW} text-muted-foreground`}>
          {t('chat.dictation.silence')}
        </p>
      )
    case 'limit':
      return (
        <p role="status" className={`${ROW} text-muted-foreground`}>
          {t('chat.dictation.limit', { count: message.minutes })}
        </p>
      )
    case 'microphone':
      return (
        <p role="alert" className={`${ROW} text-primary`}>
          {microphone(message.problem)}
        </p>
      )
    case 'error':
      return (
        <p className={`${ROW} text-primary`}>
          <ErrorMessage error={message.error} />
        </p>
      )
  }
}
