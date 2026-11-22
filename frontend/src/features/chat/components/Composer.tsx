import { Paperclip, Square } from 'lucide-react'
import { useId, useRef, useState, type KeyboardEvent } from 'react'
import { ErrorMessage, type AppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'
import { attached, blocked, flagged, undecided, withRefusal } from '../model/attachments'
import type { Attachment } from '../model/thread'
import { useAttachments } from '../model/useAttachments'
import { AttachmentChips } from './AttachmentChips'

export interface ComposerProps {
  running: boolean
  /** Step indicator while the agent works, e.g. "Step 4 · drafting". */
  progress: string | undefined
  /** The conversation written to: the attachments do not follow the user into another one. */
  scope?: unknown
  /** Kinds the selected model reads natively (E17-3); undefined: unknown. */
  modelReads?: readonly string[] | undefined
  /** The conversation written to ('' or undefined before its first message): its model estimates a summary. */
  conversationId?: string | undefined
  /** The refusal of the last send: a text over the model's budget gets its choices back. */
  refusal?: AppError | undefined
  /** Resolves to whether the message went; the attachments are kept when it did not. */
  onSend: (text: string, attachments: Attachment[]) => Promise<boolean>
  onStop: () => void
}

/**
 * Composer: attachments (E17-4), textarea, hint bar, step indicator and Stop
 * while working.
 */
export function Composer({ running, progress, scope, modelReads, conversationId, refusal, onSend, onStop }: ComposerProps) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const { chips: held, failure, picking, pick, remove, send, ...overflow } = useAttachments(scope, conversationId ?? '')
  const attachButton = useRef<HTMLButtonElement>(null)
  const blockedHint = useId()
  const chips = withRefusal(held, refusal)
  const files = attached(chips)
  const isBlocked = blocked(chips, modelReads)
  const isFlagged = flagged(chips, modelReads)
  const isUndecided = chips.some(undecided)
  const empty = text.trim() === '' && files.length === 0

  const submit = () => {
    if (running || empty || isBlocked) {
      return
    }
    const message = text.trim()
    setText('')
    send((attachments) => onSend(message, attachments))
  }
  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault()
      submit()
    }
  }

  return (
    <div className="max-w-[640px] rounded-md border bg-card">
      <AttachmentChips
        chips={chips}
        reads={modelReads}
        actions={{
          onRemove: (key) => {
            remove(key)
            // The removed button is gone: keep the focus in the composer.
            attachButton.current?.focus()
          },
          onTruncate: overflow.truncate,
          onSummarize: overflow.summarize,
          onConfirmSummary: overflow.confirmSummary,
          onSummarizeWithSelected: overflow.summarizeWithSelected,
          onCancelSummary: overflow.cancelSummary,
        }}
      />
      {failure !== undefined && (
        <p className="px-3 pt-2 text-[12px] text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      <Textarea
        aria-label={t('chat.label')}
        placeholder={t('chat.placeholder')}
        value={text}
        onChange={(event) => {
          setText(event.target.value)
        }}
        onKeyDown={onKeyDown}
      />
      <div className="flex items-center gap-2.5 border-t py-1.5 pr-1.5 pl-1.5 text-[12px]">
        <Button
          ref={attachButton}
          variant="ghost"
          size="icon-sm"
          aria-label={t('chat.attachments.attach')}
          title={t('chat.attachments.attach')}
          disabled={picking}
          onClick={pick}
        >
          <Paperclip aria-hidden className="size-4" />
        </Button>
        {isFlagged || isUndecided ? (
          <span id={blockedHint} className="min-w-0 text-primary">
            {t(isFlagged ? 'chat.attachments.blocked' : 'chat.attachments.choose')}
          </span>
        ) : (
          <span className="text-muted-foreground">{t('chat.hint')}</span>
        )}
        {running ? (
          <>
            {progress !== undefined && (
              <span role="status" className="ml-auto flex items-center gap-1.5 text-foreground/70">
                <span aria-hidden className="size-1.5 rounded-full bg-primary" />
                {progress}
              </span>
            )}
            <Button
              size="sm"
              aria-keyshortcuts="Escape"
              className={progress === undefined ? 'ml-auto' : ''}
              onClick={onStop}
            >
              <Square aria-hidden className="size-3" />
              {t('chat.stop')}
              <span aria-hidden className="font-mono font-normal opacity-70">
                {t('chat.escape')}
              </span>
            </Button>
          </>
        ) : (
          <Button
            size="sm"
            variant="primary"
            className="ml-auto"
            disabled={empty || isBlocked}
            aria-describedby={isFlagged || isUndecided ? blockedHint : undefined}
            onClick={submit}
          >
            {t('chat.send')}
          </Button>
        )}
      </div>
    </div>
  )
}
