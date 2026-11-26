import { Check, Copy, Type } from 'lucide-react'
import { memo, useRef, type ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Markdown, plainText, useCopy } from '@/shared/ui/markdown'
import { openExternal } from '../api/chat'
import type { ToolCall, Turn } from '../model/thread'
import { UsageLine } from './UsageLine'

export interface AssistantTurnProps {
  turn: Turn
  /** Currency of the costs. */
  currency: string
  /** Text still being generated: shows the block cursor. */
  streaming: boolean
  /** Renders a tool call block (E7-4). */
  renderToolCall: (call: ToolCall) => ReactNode
}

/** Copy of a finished answer, as Markdown or as the text it reads as. */
function AnswerActions({ text, rendered }: { text: string; rendered: () => HTMLElement | null }) {
  const { t } = useTranslation()
  const markdown = useCopy()
  const plain = useCopy()
  const button =
    'inline-flex size-7 cursor-pointer items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none'
  return (
    <div
      role="toolbar"
      aria-label={t('markdown.message.actions')}
      className="-ml-1.5 flex gap-0.5 opacity-0 transition-opacity group-hover/turn:opacity-100 focus-within:opacity-100"
    >
      <button
        type="button"
        className={button}
        aria-label={markdown.copied ? t('markdown.copied') : t('markdown.message.copy')}
        onClick={() => {
          markdown.copy(text)
        }}
      >
        {markdown.copied ? <Check aria-hidden className="size-3.5" /> : <Copy aria-hidden className="size-3.5" />}
      </button>
      <button
        type="button"
        className={button}
        aria-label={plain.copied ? t('markdown.copied') : t('markdown.message.copyText')}
        onClick={() => {
          const element = rendered()
          plain.copy(element === null ? text : plainText(element))
        }}
      >
        {plain.copied ? <Check aria-hidden className="size-3.5" /> : <Type aria-hidden className="size-3.5" />}
      </button>
    </div>
  )
}

/**
 * Assistant turn: accent label, no bubble, Markdown and tool blocks, then
 * the copy actions once the answer is complete. Memoised: while an answer
 * streams, the earlier turns do not render again.
 */
export const AssistantTurn = memo(function AssistantTurn({
  turn,
  currency,
  streaming,
  renderToolCall,
}: AssistantTurnProps) {
  const { t } = useTranslation()
  const body = useRef<HTMLDivElement>(null)
  return (
    <div className="group/turn flex max-w-[640px] flex-col gap-2">
      <div className="text-[12px] font-medium text-primary">{t('chat.assistant')}</div>
      {turn.toolCalls.map((call) => (
        <div key={call.id}>{renderToolCall(call)}</div>
      ))}
      {(turn.text !== '' || streaming) && (
        <div className="[text-wrap:pretty]">
          {turn.text !== '' && (
            <Markdown ref={body} onOpenLink={openExternal} streaming={streaming}>
              {turn.text}
            </Markdown>
          )}
          {streaming && (
            <span
              role="status"
              aria-label={t('chat.generating')}
              className="ml-0.5 inline-block h-4 w-2 animate-pulse bg-primary align-[-3px]"
            />
          )}
        </div>
      )}
      {!streaming && turn.text !== '' && <AnswerActions text={turn.text} rendered={() => body.current} />}
      {!streaming && turn.usage !== undefined && turn.usage.length > 0 && (
        <UsageLine usage={turn.usage} toolCalls={turn.toolCalls} currency={currency} />
      )}
    </div>
  )
})
