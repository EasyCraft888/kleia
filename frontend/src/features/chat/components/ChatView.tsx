import { useEffect, useRef, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { useChat } from '../model/useChat'
import { progress, type ToolCall } from '../model/thread'
import { AssistantTurn } from './AssistantTurn'
import { Composer } from './Composer'
import { UserTurn } from './UserTurn'

export interface ChatViewProps {
  conversationId: string | undefined
  /** Creates a conversation for the first message when none is open. */
  createConversation: () => Promise<string>
  /** Called once that conversation exists, to open it. */
  onConversationCreated: (id: string) => void
  /** Renders a tool call block; a plain line by default. */
  renderToolCall?: (call: ToolCall) => ReactNode
  /** Above the thread (taint banner, E7-7). */
  banner?: (tainted: boolean) => ReactNode
}

function isDialogOpen(): boolean {
  return document.querySelector('[role="dialog"], [role="alertdialog"]') !== null
}

/** Thread (640px max) and composer. Esc stops the agent. */
function PlainToolCall({ call }: { call: ToolCall }) {
  return <div className="font-mono text-[12px] text-muted-foreground">{call.name}</div>
}

export function ChatView({
  conversationId,
  createConversation,
  onConversationCreated,
  renderToolCall = (call) => <PlainToolCall call={call} />,
  banner,
}: ChatViewProps) {
  const { t } = useTranslation()
  const { thread, failure, send, cancel } = useChat(conversationId, createConversation, onConversationCreated)
  const end = useRef<HTMLDivElement>(null)
  const last = thread.turns.at(-1)

  useEffect(() => {
    end.current?.scrollIntoView({ block: 'end' })
  }, [thread])

  useEffect(() => {
    if (!thread.running) {
      return
    }
    const onKeyDown = (event: KeyboardEvent) => {
      // Esc inside a dialog belongs to the dialog (validation: Esc = refuse).
      if (event.key === 'Escape' && !event.defaultPrevented && !isDialogOpen()) {
        cancel()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [thread.running, cancel])

  const { step, activity } = progress(thread)
  const label =
    activity === undefined
      ? t('chat.step', { n: step, activity: t('chat.activity.thinking') })
      : t('chat.step', { n: step, activity: activity === 'writing' ? t('chat.activity.writing') : activity })

  return (
    <div className="flex h-full min-h-0 flex-col">
      {banner?.(thread.tainted)}
      <section aria-label={t('chat.thread')} className="min-h-0 flex-1 overflow-y-auto px-7 py-6">
        <div className="flex flex-col gap-[22px]">
          {thread.turns.length === 0 && <p className="text-muted-foreground">{t('shell.emptyConversation')}</p>}
          {thread.turns.map((turn, i) =>
            turn.role === 'user' ? (
              <UserTurn key={i} turn={turn} />
            ) : (
              <AssistantTurn
                key={i}
                turn={turn}
                streaming={thread.running && turn === last}
                renderToolCall={renderToolCall}
              />
            ),
          )}
          {thread.error !== undefined &&
            (thread.error.code === 'cancelled' ? (
              <p className="max-w-[640px] text-muted-foreground">{t('chat.stopped')}</p>
            ) : (
              <p className="max-w-[640px] text-primary">
                <ErrorMessage error={thread.error} />
              </p>
            ))}
          <div ref={end} />
        </div>
      </section>
      <div className="flex-none px-7 pb-[18px]">
        {failure !== undefined && (
          <p className="mb-2 max-w-[640px] text-primary">
            <ErrorMessage error={failure} />
          </p>
        )}
        <Composer running={thread.running} progress={label} onSend={send} onStop={cancel} />
      </div>
    </div>
  )
}
