import type { ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Markdown } from '@/shared/ui/markdown'
import { openExternal } from '../api/chat'
import type { ToolCall, Turn } from '../model/thread'

export interface AssistantTurnProps {
  turn: Turn
  /** Text still being generated: shows the block cursor. */
  streaming: boolean
  /** Renders a tool call block (E7-4). */
  renderToolCall: (call: ToolCall) => ReactNode
}

/** Assistant turn: accent label, no bubble, Markdown and tool blocks. */
export function AssistantTurn({ turn, streaming, renderToolCall }: AssistantTurnProps) {
  const { t } = useTranslation()
  return (
    <div className="flex max-w-[640px] flex-col gap-2">
      <div className="text-[12px] font-medium text-primary">{t('chat.assistant')}</div>
      {turn.toolCalls.map((call) => (
        <div key={call.id}>{renderToolCall(call)}</div>
      ))}
      {(turn.text !== '' || streaming) && (
        <div className="[text-wrap:pretty]">
          {turn.text !== '' && <Markdown onOpenLink={openExternal}>{turn.text}</Markdown>}
          {streaming && (
            <span
              role="status"
              aria-label={t('chat.generating')}
              className="ml-0.5 inline-block h-4 w-2 bg-primary align-[-3px]"
            />
          )}
        </div>
      )}
    </div>
  )
}
