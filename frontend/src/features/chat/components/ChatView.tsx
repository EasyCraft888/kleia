import { useEffect, useRef } from 'react'
import { ErrorMessage, useErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { useChat } from '../model/useChat'
import { useModelReads } from '../model/useModelReads'
import { resultView, type ResultViews } from '../model/resultViews'
import { progress } from '../model/thread'
import { AssistantTurn } from './AssistantTurn'
import { useQuestions } from '../model/useQuestions'
import { Composer } from './Composer'
import { QuestionCard } from './QuestionCard'
import { TaintBanner } from './TaintBanner'
import { ToolCallBlock } from './ToolCallBlock'
import { UserTurn } from './UserTurn'

export interface ChatViewProps {
  conversationId: string | undefined
  /** Creates a conversation for the first message when none is open. */
  createConversation: () => Promise<string>
  /** Called once that conversation exists, to open it. */
  onConversationCreated: (id: string) => void
  /** Dedicated views of the tool results, by tool name (E8-3). */
  resultViews?: ResultViews
  /** "Sources" of the taint banner: explains where external content comes from. */
  onShowSources: () => void
}

function isDialogOpen(): boolean {
  return document.querySelector('[role="dialog"], [role="alertdialog"]') !== null
}

/** Thread (640px max) and composer. Esc stops the agent. */
export function ChatView({
  conversationId,
  createConversation,
  onConversationCreated,
  resultViews,
  onShowSources,
}: ChatViewProps) {
  const { t } = useTranslation()
  const message = useErrorMessage()
  const { thread, failure, send, cancel, scope } = useChat(conversationId, createConversation, onConversationCreated)
  const questions = useQuestions(conversationId)
  const reads = useModelReads(conversationId)
  const end = useRef<HTMLDivElement>(null)
  const last = thread.turns.at(-1)

  useEffect(() => {
    end.current?.scrollIntoView({ block: 'end' })
  }, [thread, questions])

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
      {thread.tainted && <TaintBanner onShowSources={onShowSources} />}
      <section aria-label={t('chat.thread')} className="min-h-0 flex-1 overflow-y-auto px-7 py-6">
        <div className="flex flex-col gap-[22px]">
          {thread.turns.length === 0 && <p className="text-muted-foreground">{t('shell.emptyConversation')}</p>}
          {thread.turns.map((turn, i) =>
            turn.role === 'user' ? (
              <UserTurn key={i} turn={turn} conversationId={conversationId ?? ''} />
            ) : (
              <AssistantTurn
                key={i}
                turn={turn}
                currency={thread.currency ?? 'EUR'}
                streaming={thread.running && turn === last}
                renderToolCall={(call) => <ToolCallBlock call={call} view={resultView(resultViews, call)} />}
              />
            ),
          )}
          {questions.map((q) => (
            <QuestionCard key={q.id} question={q} />
          ))}
          {thread.notice !== undefined && (
            <p role="status" className="max-w-[640px] text-[13px] text-muted-foreground">
              {message(thread.notice)}
            </p>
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
        <Composer
          running={thread.running}
          progress={label}
          scope={scope}
          modelReads={reads}
          conversationId={conversationId}
          refusal={failure}
          onSend={send}
          onStop={cancel}
        />
      </div>
    </div>
  )
}
