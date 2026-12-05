import { Mic, Paperclip, Sparkles, Square, X } from 'lucide-react'
import { useCallback, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { ErrorMessage, type AppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'
import { spaced } from '../model/dictation'
import { attached, blocked, flagged, readNatively, toRef, undecided, withRefusal } from '../model/attachments'
import type { Attachment } from '../model/thread'
import { useAttachments } from '../model/useAttachments'
import { useDictation } from '../model/useDictation'
import { attachmentTokens, useEstimate } from '../model/useEstimate'
import { usePaste } from '../model/usePaste'
import { AttachmentChips } from './AttachmentChips'
import { DictationStatus } from './DictationStatus'
import { EstimateLine, WindowWarning } from './MessageEstimate'

/** A skill the user can invoke from the composer (an enabled one). */
export interface SkillOption {
  name: string
  description: string
}

export interface ComposerProps {
  running: boolean
  /** Step indicator while the agent works, e.g. "Step 4 · drafting". */
  progress: string | undefined
  /** The conversation written to: the attachments do not follow the user into another one. */
  scope?: unknown
  /** Kinds the selected model reads natively (E17-3); undefined: unknown. */
  modelReads?: readonly string[] | undefined
  /** The selected model, "provider/model": the message is estimated again when it changes (E17-15). */
  model?: string | undefined
  /** The conversation written to ('' or undefined before its first message): its model estimates a summary. */
  conversationId?: string | undefined
  /** The refusal of the last send: a text over the model's budget gets its choices back. */
  refusal?: AppError | undefined
  /** The enabled skills, offered when the message starts with "/" (E18-8). */
  skills?: readonly SkillOption[]
  /** No model is configured (F1-5): Send is disabled. */
  noModel?: boolean
  /**
   * The next message the light model suggests (F15-4): grey text in the
   * empty composer, typed in by Tab.
   */
  suggestion?: string | undefined
  /** The user typed or took the suggestion: it does not come back for this turn. */
  onDismissSuggestion?: () => void
  /**
   * Resolves to whether the message went; the attachments are kept when it
   * did not. skill is the skill chosen for this message, if any.
   */
  onSend: (text: string, attachments: Attachment[], skill?: string) => Promise<boolean>
  onStop: () => void
}

/** A "/" at the start, then the beginning of a name: the skill menu. */
const SLASH = /^\/([a-z0-9-]*)$/

/** Why Send is disabled without a model; its message links to the provider settings (F1-5). */
const NO_MODEL: AppError = { code: 'model.not_configured', params: {} }

/**
 * Composer: attachments (E17-4), pasted ones included (E17-6), textarea,
 * hint bar, step indicator and Stop while working. Typing "/" lists the
 * enabled skills, filtered as the user types; the one chosen shows as a chip
 * and is loaded for the message. Anything else, "/unknown" included, is sent
 * as plain text.
 */
export function Composer({
  running,
  progress,
  scope,
  modelReads,
  model,
  conversationId,
  refusal,
  skills = [],
  noModel = false,
  suggestion,
  onDismissSuggestion,
  onSend,
  onStop,
}: ComposerProps) {
  const { t } = useTranslation()
  const ids = useId()
  const [text, setText] = useState('')
  const [skill, setSkill] = useState<string | undefined>(undefined)
  const [active, setActive] = useState(0)
  const [dismissed, setDismissed] = useState<string | undefined>(undefined)

  const query = skill === undefined && text !== dismissed ? SLASH.exec(text)?.[1] : undefined
  const matches = query === undefined ? [] : skills.filter((s) => s.name.startsWith(query))
  const open = matches.length > 0
  const highlighted = Math.min(active, matches.length - 1)

  const choose = (name: string) => {
    setSkill(name)
    setText('')
    setActive(0)
  }
  const {
    chips: held,
    failure,
    picking,
    pick,
    remove,
    paste,
    unpaste,
    send,
    ...overflow
  } = useAttachments(scope, conversationId ?? '')
  const attachButton = useRef<HTMLButtonElement>(null)
  const field = useRef<HTMLTextAreaElement>(null)
  // Where the cursor goes once a text typed in by Kleia is rendered.
  const cursor = useRef<number | undefined>(undefined)
  // Types a text in at the cursor, over the selection; at the end when the
  // field was never focused. Through the editing command when the WebView
  // has it, so Undo takes it back; otherwise through the state.
  const insert = useCallback(
    (value: string) => {
      const el = field.current
      if (el === null) {
        return
      }
      const start = el.selectionStart
      const end = el.selectionEnd
      el.focus()
      el.setSelectionRange(start, end)
      // execCommand is deprecated, but the only way into the field's undo stack.
      // eslint-disable-next-line @typescript-eslint/no-deprecated -- no other API inserts text undoably
      if (typeof document.execCommand === 'function' && document.execCommand('insertText', false, value)) {
        return
      }
      const current = el.value
      cursor.current = start + value.length
      setText(current.slice(0, start) + value + current.slice(end))
    },
    [setText],
  )
  useLayoutEffect(() => {
    const el = field.current
    if (cursor.current === undefined || el === null) {
      return
    }
    el.focus()
    el.setSelectionRange(cursor.current, cursor.current)
    cursor.current = undefined
  }, [text])
  const { onPaste, onFocus } = usePaste({ chips: held, paste, insert })
  // The dictated text goes in at the cursor, after a space when needed (E17-14).
  const dictated = useCallback(
    (said: string) => {
      const el = field.current
      insert(spaced(el === null ? '' : el.value.slice(0, el.selectionStart), said))
    },
    [insert],
  )
  const dictation = useDictation({ scope, onText: dictated })
  const dictating =
    dictation.state.step === 'starting' ||
    dictation.state.step === 'recording' ||
    dictation.state.step === 'transcribing'
  const blockedHint = useId()
  const noModelHint = useId()
  const chips = withRefusal(readNatively(held, modelReads), refusal)
  const files = attached(chips)
  const isBlocked = blocked(chips, modelReads)
  const isFlagged = flagged(chips, modelReads)
  const isUndecided = chips.some(undecided)
  const empty = text.trim() === '' && files.length === 0
  // The suggestion shows in an empty field only, whatever is attached.
  const suggested = suggestion !== undefined && text === '' && !running ? suggestion : undefined
  const transcripts = chips.filter((c) => c.state === 'ready' && c.transcription?.step === 'done').length
  const estimate = useEstimate(conversationId ?? '', text, files.map(toRef), model, transcripts)
  const showEstimate = estimate !== undefined && !running

  const submit = () => {
    if (running || empty || isBlocked || noModel) {
      return
    }
    const message = text.trim()
    const chosen = skill
    setText('')
    setSkill(undefined)
    send((attachments) => onSend(message, attachments, chosen))
  }
  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (open) {
      const choice = matches[highlighted]
      switch (event.key) {
        case 'ArrowDown':
          event.preventDefault()
          setActive((highlighted + 1) % matches.length)
          return
        case 'ArrowUp':
          event.preventDefault()
          setActive((highlighted - 1 + matches.length) % matches.length)
          return
        case 'Enter':
        case 'Tab':
          if (choice !== undefined && !event.nativeEvent.isComposing) {
            event.preventDefault()
            choose(choice.name)
          }
          return
        case 'Escape':
          event.preventDefault()
          event.stopPropagation()
          setDismissed(text)
          return
      }
    }
    // Tab types the suggestion in, undoably, without sending it (F15-4);
    // the skill menu above keeps Tab while it is open.
    if (
      event.key === 'Tab' &&
      suggested !== undefined &&
      !event.shiftKey &&
      !event.altKey &&
      !event.ctrlKey &&
      !event.metaKey &&
      !event.nativeEvent.isComposing
    ) {
      event.preventDefault()
      onDismissSuggestion?.()
      insert(suggested)
      return
    }
    if (event.key === 'Backspace' && text === '' && skill !== undefined) {
      setSkill(undefined)
      return
    }
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault()
      submit()
    }
  }

  return (
    <div className="relative max-w-[640px] rounded-md border bg-card">
      {open && (
        <ul
          id={`${ids}-skills`}
          role="listbox"
          aria-label={t('chat.skills.menu')}
          className="absolute bottom-full left-0 mb-1 max-h-60 w-full overflow-y-auto rounded-md border bg-card p-1 shadow-md"
        >
          {matches.map((s, i) => (
            <li
              key={s.name}
              id={`${ids}-skill-${s.name}`}
              role="option"
              aria-selected={i === highlighted}
              className={cn('flex cursor-pointer flex-col rounded-sm px-2 py-1.5', i === highlighted && 'bg-selected')}
              onMouseDown={(event) => {
                event.preventDefault()
                choose(s.name)
              }}
            >
              <span className="font-mono text-[13px]">/{s.name}</span>
              <span className="truncate text-[12px] text-muted-foreground">{s.description}</span>
            </li>
          ))}
        </ul>
      )}
      <AttachmentChips
        chips={chips}
        reads={modelReads}
        estimates={attachmentTokens(estimate)}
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
          onPasteAsText: (key) => {
            const pasted = unpaste(key)
            if (pasted !== undefined) {
              insert(pasted)
            }
          },
          onCancelTranscription: overflow.cancelTranscription,
          onRetryTranscription: overflow.retryTranscription,
        }}
      />
      <DictationStatus dictation={dictation} />
      {failure !== undefined && (
        <p className="px-3 pt-2 text-[12px] text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {noModel && (
        <p id={noModelHint} className="px-3 pt-2 text-[12px] text-primary">
          <ErrorMessage error={NO_MODEL} />
        </p>
      )}
      <WindowWarning shown={estimate?.exceedsWindow === true && !running} />
      {skill !== undefined && (
        <div className="flex px-3 pt-2">
          <span className="inline-flex items-center gap-1 rounded-[5px] bg-brand-100 px-1.5 text-[12px] leading-[20px] font-medium text-brand-800">
            <Sparkles aria-hidden className="size-3" />
            {t('chat.skills.chip', { name: skill })}
            <button
              type="button"
              className="cursor-pointer"
              aria-label={t('chat.skills.remove', { name: skill })}
              onClick={() => {
                setSkill(undefined)
              }}
            >
              <X aria-hidden className="size-3" />
            </button>
          </span>
        </div>
      )}
      <span aria-live="polite" aria-atomic className="sr-only">
        {suggested === undefined ? '' : t('chat.suggestion.announce', { text: suggested })}
      </span>
      <div className="grid">
        <Textarea
          ref={field}
          aria-label={t('chat.label')}
          placeholder={suggested === undefined ? t('chat.placeholder') : undefined}
          className="col-start-1 row-start-1"
          value={text}
          role={open ? 'combobox' : undefined}
          aria-expanded={open ? true : undefined}
          aria-controls={open ? `${ids}-skills` : undefined}
          aria-activedescendant={open ? `${ids}-skill-${matches[highlighted]?.name ?? ''}` : undefined}
          onChange={(event) => {
            setText(event.target.value)
            setActive(0)
            // The first character typed hides the suggestion for this turn.
            if (suggestion !== undefined && event.target.value !== '') {
              onDismissSuggestion?.()
            }
          }}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
          onFocus={onFocus}
        />
        {suggested !== undefined && (
          <div
            aria-hidden
            className="pointer-events-none col-start-1 row-start-1 px-3 py-2.5 text-[14px] leading-normal break-words whitespace-pre-wrap text-muted-foreground"
          >
            {suggested}{' '}
            <kbd className="ml-1 rounded-[4px] border px-1 align-middle font-mono text-[11px] leading-4">
              {t('chat.suggestion.key')}
            </kbd>
          </div>
        )}
      </div>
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
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('chat.dictation.dictate')}
          title={t('chat.dictation.dictate')}
          disabled={dictating}
          onClick={dictation.start}
        >
          <Mic aria-hidden className="size-4" />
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
          <>
            {showEstimate && <EstimateLine estimate={estimate} className="ml-auto" />}
            <Button
              size="sm"
              variant="primary"
              className={showEstimate ? '' : 'ml-auto'}
              disabled={empty || isBlocked || noModel}
              aria-describedby={noModel ? noModelHint : isFlagged || isUndecided ? blockedHint : undefined}
              onClick={submit}
            >
              {t('chat.send')}
            </Button>
          </>
        )}
      </div>
    </div>
  )
}
