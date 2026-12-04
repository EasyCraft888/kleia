import { Ban, Check, ChevronDown, CircleAlert, CircleStop, Hourglass, LoaderCircle } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatSeconds } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/shared/ui/collapsible'
import { activity, activityLine } from '../model/activity'
import { delegateModel, subAgentWorking, type ToolCall, type ToolStatus } from '../model/thread'

const ICONS: Record<ToolStatus, ReactNode> = {
  success: <Check aria-hidden />,
  running: <LoaderCircle aria-hidden className="animate-spin" />,
  awaiting: <Hourglass aria-hidden />,
  refused: <Ban aria-hidden />,
  error: <CircleAlert aria-hidden />,
  stopped: <CircleStop aria-hidden />,
}

/** A sub-agent stopped because the answer ended says so; any other status is its own label. */
function statusKey(call: ToolCall) {
  if (call.status === 'stopped' && call.error?.code === 'subagent.stopped_answer_ended') {
    return 'tool.status.stoppedAnswerEnded'
  }
  if (call.status === 'stopped' && call.error?.code === 'subagent.cancelled_by_user') {
    return 'tool.status.cancelledByUser'
  }
  return `tool.status.${call.status}` as const
}

/** The sub-agent's name, from its delegate call's arguments. */
function subAgentName(call: ToolCall): string {
  const args = call.args
  if (args !== null && typeof args === 'object') {
    const { name } = args as Record<string, unknown>
    if (typeof name === 'string') {
      return name
    }
  }
  return ''
}

/**
 * A running sub-agent (E37-4): its name, its model, its step (the tool it
 * runs, "Thinking" between calls, "Awaiting your confirmation") and Cancel.
 */
function SubAgentRow({ call, onCancel }: { call: ToolCall; onCancel: (() => void) | undefined }) {
  const { t } = useTranslation()
  const name = subAgentName(call)
  const model = delegateModel(call)
  let step: string = t('chat.subagents.thinking')
  if (call.status === 'awaiting') {
    step = t('chat.subagents.awaiting')
  } else if (call.step !== undefined && call.step !== '') {
    step = call.step
  }
  return (
    <div className="flex h-[34px] items-center gap-2.5 border-t px-2.5 font-sans text-[12px]">
      <span className="font-semibold">{name}</span>
      {model !== undefined && <span className="text-muted-foreground">{model}</span>}
      <span className="min-w-0 flex-1 truncate font-mono text-primary">{step}</span>
      {onCancel !== undefined && (
        <Button size="sm" variant="ghost" aria-label={t('chat.subagents.cancel', { name })} onClick={onCancel}>
          {t('chat.subagents.cancelLabel')}
        </Button>
      )}
    </div>
  )
}

/** "research → Sending email" when a sub-agent calls the tool; the agent is implicit. */
export function displayName(call: ToolCall, verb: string): string {
  const callers = (call.chain ?? []).filter((c) => !c.startsWith('agent:')).map((c) => c.slice(c.indexOf(':') + 1))
  return [...callers, verb].join(' → ')
}

function useElapsed(call: ToolCall): number | undefined {
  const [now, setNow] = useState(() => Date.now())
  const live = call.status === 'running' && call.startedAt !== undefined
  useEffect(() => {
    if (!live) {
      return
    }
    const timer = setInterval(() => {
      setNow(Date.now())
    }, 100)
    return () => {
      clearInterval(timer)
    }
  }, [live])
  if (call.durationMs !== undefined) {
    return call.durationMs
  }
  return live && call.startedAt !== undefined ? Math.max(0, now - call.startedAt) : undefined
}

export interface ToolCallBlockProps {
  call: ToolCall
  /**
   * Dedicated view of the result (e.g. the files found), shown in the thread
   * under the block; null or undefined: the text result, when expanded.
   */
  view?: ReactNode
  /** Cancels a running sub-agent of a delegate block (E37-4). */
  onCancelSubAgent?: () => void
}

/**
 * Compact 34px tool block: status icon, the action (verb and object, F1-8),
 * status, duration, chevron; expands to the tool, its raw arguments and its
 * result. A dedicated view of the result is shown directly under it. The
 * object comes from the model: a plain text node, never Markdown nor a link.
 */
export function ToolCallBlock({ call, view, onCancelSubAgent }: ToolCallBlockProps) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const elapsed = useElapsed(call)
  const { verb, object } = activity(call, t)
  const line = activityLine(call, t)
  const accent = call.status === 'running' || call.status === 'awaiting'
  const expandable = call.status !== 'running'
  const hasView = view !== undefined && view !== null

  const header = (
    <>
      <span className="flex-none [&_svg]:size-3.5">{ICONS[call.status]}</span>
      <span className="font-semibold">{displayName(call, verb)}</span>
      {/* The separator is drawn by the style: the object stays its own text. */}
      {object === undefined ? (
        <span className="min-w-0 flex-1" />
      ) : (
        <span className="min-w-0 flex-1 truncate text-muted-foreground before:content-['·_']">{object}</span>
      )}
      <span className={cn('flex-none font-sans text-[12px]', accent && 'text-primary')}>{t(statusKey(call))}</span>
      {elapsed !== undefined && (
        <span className="flex-none text-muted-foreground">{formatSeconds(elapsed, i18n.language)}</span>
      )}
    </>
  )

  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      className={cn('rounded-md border font-mono text-[12px]', accent && 'border-primary')}
      data-status={call.status}
    >
      {expandable ? (
        <CollapsibleTrigger
          aria-label={t('tool.details', { name: line })}
          className="flex h-[34px] w-full cursor-pointer items-center gap-2.5 rounded-md px-2.5 text-left hover:bg-accent"
        >
          {header}
          <ChevronDown aria-hidden className={cn('size-3.5 flex-none transition-transform', open && 'rotate-180')} />
        </CollapsibleTrigger>
      ) : (
        <div className="flex h-[34px] items-center gap-2.5 px-2.5" role="group" aria-label={line}>
          {header}
        </div>
      )}
      {/* Only once the sub-agent started: a delegate call awaiting its own confirmation has none yet. */}
      {subAgentWorking(call) && <SubAgentRow call={call} onCancel={onCancelSubAgent} />}
      <CollapsibleContent className="border-t">
        <dl className="flex flex-col gap-2 p-3">
          <dt className="font-sans text-[12px] font-medium text-muted-foreground">{t('tool.name')}</dt>
          <dd className="m-0">{call.name}</dd>
          <dt className="font-sans text-[12px] font-medium text-muted-foreground">{t('tool.arguments')}</dt>
          <dd className="m-0">
            {call.args === undefined || call.args === null ? (
              <span className="font-sans text-muted-foreground">{t('tool.noArguments')}</span>
            ) : (
              <pre className="m-0 whitespace-pre-wrap break-words">{JSON.stringify(call.args, null, 2)}</pre>
            )}
          </dd>
          {!hasView && (call.result !== undefined || call.error !== undefined) && (
            <>
              <dt className="font-sans text-[12px] font-medium text-muted-foreground">{t('tool.result')}</dt>
              <dd className="m-0">
                {call.error !== undefined ? (
                  <span className="font-sans text-primary">
                    <ErrorMessage error={call.error} />
                  </span>
                ) : (
                  <pre className="m-0 whitespace-pre-wrap break-words">{call.result}</pre>
                )}
              </dd>
            </>
          )}
        </dl>
      </CollapsibleContent>
      {hasView && <div className="border-t font-sans text-[13px]">{view}</div>}
    </Collapsible>
  )
}
