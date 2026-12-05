import { ArrowDown, Upload } from 'lucide-react'
import { useCallback, useEffect } from 'react'
import { CodeLinkButtons, ErrorMessage, useErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { useChat } from '../model/useChat'
import { useFileDrag } from '../model/useFileDrag'
import { useFollowBottom } from '../model/useFollowBottom'
import { useModelSelection } from '../model/useModelReads'
import { answerView, resultView, type ResultViews } from '../model/resultViews'
import { activity } from '../model/activity'
import { progress, WAIT_TOOL, type ToolCall } from '../model/thread'
import { AssistantTurn } from './AssistantTurn'
import { useQuestions } from '../model/useQuestions'
import { Composer, type SkillOption } from './Composer'
import { QuestionCard } from './QuestionCard'
import { TaintBanner } from './TaintBanner'
import { ToolCallBlock } from './ToolCallBlock'
import { WaitLine } from './WaitLine'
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
  /** The enabled skills, offered by "/" in the composer (E18-8). */
  skills?: readonly SkillOption[]
  /** Shows the agent's steps; false shows its answers only (display only). */
  showDetails?: boolean
}

function isDialogOpen(): boolean {
  return document.querySelector('[role="dialog"], [role="alertdialog"]') !== null
}

/**
 * Thread (640px max) and composer. Esc stops the agent. Files dragged over
 * the window show the drop overlay over the thread; dropped, they join the
 * composer (E17-5).
 */
export function ChatView({
  conversationId,
  createConversation,
  onConversationCreated,
  resultViews,
  onShowSources,
  skills,
  showDetails = true,
}: ChatViewProps) {
  const { t } = useTranslation()
  const message = useErrorMessage()
  const {
    thread,
    failure,
    send,
    cancel,
    resume,
    edit,
    fork,
    cancelSubAgent,
    scope,
    submissions,
    suggestion,
    dismissSuggestion,
  } = useChat(conversationId, createConversation, onConversationCreated)
  const questions = useQuestions(conversationId)
  const { reads, model, configured } = useModelSelection(conversationId)
  const dragging = useFileDrag()
  const last = thread.turns.at(-1)
  // Stable, so the memoised earlier turns do not render again on each chunk.
  const renderToolCall = useCallback(
    (call: ToolCall) =>
      call.name === WAIT_TOOL ? (
        <WaitLine call={call} />
      ) : (
        <ToolCallBlock
          call={call}
          view={resultView(resultViews, call)}
          onCancelSubAgent={() => {
            cancelSubAgent(call.id)
          }}
        />
      ),
    [resultViews, cancelSubAgent],
  )
  const renderAnswer = useCallback((call: ToolCall) => answerView(resultViews, call), [resultViews])

  // Stable too; the turn offers it only on a saved final answer (ADR 0091),
  // even while another turn runs.
  const title = thread.title === undefined || thread.title === '' ? t('conversations.untitled') : thread.title
  const forkFrom = useCallback(
    (index: number) => {
      fork(index, t('chat.fork.title', { title }))
    },
    [fork, t, title],
  )

  // Follows the bottom while the user reads it; a new request (sent, edited
  // or resumed) or another conversation follows again (F1-10).
  const { scrollerRef, onScroll, showJump, jump } = useFollowBottom(
    `${conversationId ?? ''}:${String(submissions)}`,
    [thread, questions],
    thread.running,
  )

  useEffect(() => {
    if (!thread.running) {
      return
    }
    const onKeyDown = (event: KeyboardEvent) => {
      // Esc inside a dialog belongs to the dialog (validation: Esc = refuse).
      // Esc during a file drag cancels the drag, not the agent.
      if (event.key === 'Escape' && !event.defaultPrevented && !dragging && !isDialogOpen()) {
        cancel()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [thread.running, cancel, dragging])

  // The step reads as the verb of the call running (F1-8).
  const { step, running, writing } = progress(thread)
  let doing: string = t('chat.activity.thinking')
  if (running !== undefined) {
    doing = activity(running, t).verb
  } else if (writing) {
    doing = t('chat.activity.writing')
  }
  const label = t('chat.step', { n: step, activity: doing })

  return (
    <div className="flex h-full min-h-0 flex-col">
      {thread.tainted && <TaintBanner onShowSources={onShowSources} />}
      <div className="relative min-h-0 flex-1">
        <section
          ref={scrollerRef}
          onScroll={onScroll}
          aria-label={t('chat.thread')}
          // Focusable from code: "New messages" leaves the focus here.
          tabIndex={-1}
          className="h-full overflow-y-auto px-7 py-6 outline-none"
        >
          <div className="flex flex-col gap-[22px]">
            {thread.turns.length === 0 && <p className="text-muted-foreground">{t('shell.emptyConversation')}</p>}
            {thread.turns.map((turn, i) =>
              turn.role === 'user' ? (
                <UserTurn
                  key={i}
                  turn={turn}
                  conversationId={conversationId ?? ''}
                  // Not while a request runs, nor on a turn not saved yet (ADR 0090).
                  onEdit={
                    thread.running || turn.index === undefined
                      ? undefined
                      : (text) => {
                          edit(i, text)
                        }
                  }
                  toolsAfter={thread.turns.slice(i + 1).some((later) => later.toolCalls.length > 0)}
                  noModel={configured === false}
                />
              ) : (
                <AssistantTurn
                  key={i}
                  turn={turn}
                  currency={thread.currency ?? 'USD'}
                  streaming={thread.running && turn === last}
                  renderToolCall={renderToolCall}
                  renderAnswer={renderAnswer}
                  showDetails={showDetails}
                  onResume={turn === last && !thread.running ? resume : undefined}
                  onFork={forkFrom}
                />
              ),
            )}
            {questions.map((q) => (
              <QuestionCard key={q.id} question={q} />
            ))}
            {thread.notices.map((notice) => (
              <p key={notice.code} role="status" className="max-w-[640px] text-[13px] text-muted-foreground">
                {message(notice)}
                <CodeLinkButtons code={notice.code} />
              </p>
            ))}
            {thread.error !== undefined &&
              (thread.error.code === 'cancelled' ? (
                <p className="max-w-[640px] text-muted-foreground">{t('chat.stopped')}</p>
              ) : (
                <p className="max-w-[640px] text-primary">
                  <ErrorMessage error={thread.error} />
                </p>
              ))}
          </div>
        </section>
        {showJump && (
          <Button
            variant="secondary"
            size="sm"
            className="absolute bottom-3 left-1/2 -translate-x-1/2 shadow-md"
            onClick={jump}
          >
            <ArrowDown />
            {t('chat.newMessages')}
          </Button>
        )}
        {dragging && (
          // Decoration only: the chips announce the files once dropped.
          <div
            aria-hidden
            className="pointer-events-none absolute inset-3 flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed border-primary bg-background/85 text-[14px] text-foreground"
          >
            <Upload className="size-6 text-primary" />
            {t('chat.attachments.dropHere')}
          </div>
        )}
      </div>
      <div className="flex-none px-7 pb-[18px]">
        {failure !== undefined && (
          <p className="mb-2 max-w-[640px] text-primary">
            <ErrorMessage error={failure} />
          </p>
        )}
        <Composer
          running={thread.running}
          progress={showDetails ? label : undefined}
          scope={scope}
          modelReads={reads}
          model={model}
          conversationId={conversationId}
          refusal={failure}
          skills={skills ?? []}
          noModel={configured === false}
          suggestion={suggestion}
          onDismissSuggestion={dismissSuggestion}
          onSend={send}
          onStop={cancel}
        />
      </div>
    </div>
  )
}
