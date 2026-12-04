import { Check, Copy, GitFork, RotateCcw, Type } from 'lucide-react'
import { memo, useCallback, useRef, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Markdown, plainText, useCopy } from '@/shared/ui/markdown'
import { openExternal } from '../api/chat'
import { resumeAction } from '../model/resume'
import type { ThreadError, ToolCall, Turn } from '../model/thread'
import { IconButton } from './IconButton'
import { UsageLine } from './UsageLine'
import { WorkingIndicator } from './WorkingIndicator'

export interface AssistantTurnProps {
  turn: Turn
  /** Currency of the costs. */
  currency: string
  /** Text still being generated: shows the block cursor. */
  streaming: boolean
  /** Renders a tool call block (E7-4). */
  renderToolCall: (call: ToolCall) => ReactNode
  /** Renders a call's result that is an answer (a file made, F7-13), or undefined. */
  renderAnswer: (call: ToolCall) => ReactNode
  /** Shows the agent's steps (tool blocks, usage); false shows the answer only. */
  showDetails: boolean
  /** Resumes the turn, when it failed and is the last one (ADR 0089); absent: nothing to resume. */
  onResume?: (() => void) | undefined
  /**
   * Copies the conversation up to the answer whose turn opens at `index` in
   * the stored history (ADR 0091). Offered only on a saved final answer
   * (`turn.forkable`), never while it is written.
   */
  onFork?: ((index: number) => void) | undefined
}

/**
 * The error a turn ended on, under it (ADR 0089), and the action that
 * resumes it: "Continue" after the turn limit, none for a refused key or an
 * unknown model (their message links to the settings, F1-2), "Retry"
 * otherwise.
 */
function TurnFailure({ failure, onResume }: { failure: ThreadError; onResume: (() => void) | undefined }) {
  const { t } = useTranslation()
  const action = resumeAction(failure.code)
  return (
    <div className="flex flex-col items-start gap-1.5">
      {failure.code === 'cancelled' ? (
        <p className="text-muted-foreground">{t('chat.stopped')}</p>
      ) : (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {onResume !== undefined && action !== undefined && (
        <Button type="button" variant="secondary" size="sm" onClick={onResume}>
          <RotateCcw aria-hidden className="size-3.5" />
          {action === 'continue' ? t('chat.continue') : t('chat.retry')}
        </Button>
      )}
    </div>
  )
}

/**
 * Copy of a finished answer, as Markdown or as the text it reads as, and
 * the fork from it when offered.
 */
function AnswerActions({
  text,
  rendered,
  onFork,
}: {
  text: string
  /** The answer's texts as rendered, in order; none: the Markdown is copied. */
  rendered: () => HTMLElement[]
  onFork: (() => void) | undefined
}) {
  const { t } = useTranslation()
  const markdown = useCopy()
  const plain = useCopy()
  return (
    <div
      role="toolbar"
      aria-label={t('markdown.message.actions')}
      className="-ml-1.5 flex gap-0.5 opacity-0 transition-opacity group-hover/turn:opacity-100 focus-within:opacity-100"
    >
      <IconButton
        aria-label={markdown.copied ? t('markdown.copied') : t('markdown.message.copy')}
        onClick={() => {
          markdown.copy(text)
        }}
      >
        {markdown.copied ? <Check aria-hidden className="size-3.5" /> : <Copy aria-hidden className="size-3.5" />}
      </IconButton>
      <IconButton
        aria-label={plain.copied ? t('markdown.copied') : t('markdown.message.copyText')}
        onClick={() => {
          // Each text of the answer, as it reads; never its tool blocks.
          const elements = rendered()
          plain.copy(elements.length === 0 ? text : elements.map((element) => plainText(element)).join('\n\n'))
        }}
      >
        {plain.copied ? <Check aria-hidden className="size-3.5" /> : <Type aria-hidden className="size-3.5" />}
      </IconButton>
      {onFork !== undefined && (
        <IconButton aria-label={t('chat.fork.action')} onClick={onFork}>
          <GitFork aria-hidden className="size-3.5" />
        </IconButton>
      )}
    </div>
  )
}

/** A text of an answer, as Markdown, with the cursor while it is written. */
function TextPart({
  position,
  text,
  streaming,
  cursor,
  register,
}: {
  position: number
  text: string
  streaming: boolean
  cursor: boolean
  register: (position: number, element: HTMLElement | null) => void
}) {
  const { t } = useTranslation()
  // Stable: a streamed chunk does not render the earlier texts again.
  const ref = useCallback(
    (element: HTMLElement | null) => {
      register(position, element)
    },
    [register, position],
  )
  return (
    <div className="[text-wrap:pretty]">
      <Markdown ref={ref} onOpenLink={openExternal} streaming={streaming}>
        {text}
      </Markdown>
      {cursor && (
        <span
          role="status"
          aria-label={t('chat.generating')}
          className="ml-0.5 inline-block h-4 w-2 animate-pulse bg-primary align-[-3px]"
        />
      )}
    </div>
  )
}

function isWorking(call: ToolCall): boolean {
  return call.status === 'running' || call.status === 'awaiting'
}

/**
 * Assistant turn: accent label, no bubble, its texts (Markdown) and tool
 * blocks in the order they happened (F1-8), then the copy actions once the
 * answer is complete. While the agent works without writing, the working
 * indicator, also after a call until the next text; while it writes, the
 * block cursor after the text being written, the last part.
 * Without the details, only the answer: its texts, then the results that are
 * answers (the card of a file made, F7-13); a finished turn with neither is
 * not shown, unless it failed. A failed turn shows its error, and the last
 * one the action that resumes it. Memoised: while an answer streams, the
 * earlier turns do not render again.
 */
export const AssistantTurn = memo(function AssistantTurn({
  turn,
  currency,
  streaming,
  renderToolCall,
  renderAnswer,
  showDetails,
  onResume,
  onFork,
}: AssistantTurnProps) {
  const { t } = useTranslation()
  // The rendered texts, by their position in the parts: the plain-text copy
  // reads them.
  const texts = useRef(new Map<number, HTMLElement>())
  const register = useCallback((position: number, element: HTMLElement | null) => {
    if (element === null) {
      texts.current.delete(position)
    } else {
      texts.current.set(position, element)
    }
  }, [])
  const answers = showDetails
    ? []
    : turn.toolCalls.flatMap((call) => {
        const answer = renderAnswer(call)
        return answer === undefined || answer === null ? [] : [{ id: call.id, answer }]
      })
  if (!showDetails && !streaming && turn.text === '' && answers.length === 0 && turn.failure === undefined) {
    return null
  }
  const lastPart = turn.parts.length - 1
  // After a call, until the next text, the agent works without writing.
  const working =
    streaming && (turn.text === '' || turn.toolCalls.some(isWorking) || turn.parts[lastPart]?.kind === 'tool')
  const forkIndex = turn.index
  const calls = new Map(turn.toolCalls.map((call) => [call.id, call]))
  return (
    <div className="group/turn flex max-w-[640px] flex-col gap-2">
      <div className="text-[12px] font-medium text-primary">{t('chat.assistant')}</div>
      {turn.parts.map((part, position) => {
        if (part.kind === 'tool') {
          const call = calls.get(part.id)
          return showDetails && call !== undefined ? <div key={`tool-${part.id}`}>{renderToolCall(call)}</div> : null
        }
        // Only the text being written, the last part, streams with the cursor.
        const live = streaming && position === lastPart
        return (
          <TextPart
            key={`text-${String(position)}`}
            position={position}
            text={part.text}
            streaming={live}
            cursor={live && !working}
            register={register}
          />
        )
      })}
      {answers.map(({ id, answer }) => (
        <div key={id}>{answer}</div>
      ))}
      {working && <WorkingIndicator />}
      {!streaming && turn.text !== '' && (
        <AnswerActions
          text={turn.text}
          rendered={() =>
            [...texts.current.entries()].sort(([first], [second]) => first - second).map(([, element]) => element)
          }
          onFork={
            onFork !== undefined && turn.forkable === true && forkIndex !== undefined
              ? () => {
                  onFork(forkIndex)
                }
              : undefined
          }
        />
      )}
      {showDetails && !streaming && turn.usage !== undefined && turn.usage.length > 0 && (
        <UsageLine usage={turn.usage} toolCalls={turn.toolCalls} currency={currency} />
      )}
      {!streaming && turn.failure !== undefined && <TurnFailure failure={turn.failure} onResume={onResume} />}
    </div>
  )
})
