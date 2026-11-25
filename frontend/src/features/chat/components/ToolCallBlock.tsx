import { Ban, Check, ChevronDown, CircleAlert, Hourglass, LoaderCircle } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatSeconds } from '@/shared/lib/format'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/shared/ui/collapsible'
import type { ToolCall, ToolStatus } from '../model/thread'

const ICONS: Record<ToolStatus, ReactNode> = {
  success: <Check aria-hidden />,
  running: <LoaderCircle aria-hidden className="animate-spin" />,
  awaiting: <Hourglass aria-hidden />,
  refused: <Ban aria-hidden />,
  error: <CircleAlert aria-hidden />,
}

/** `key="value", n=3`: a one-line preview of the arguments. */
export function previewArgs(args: unknown): string {
  if (args === null || typeof args !== 'object' || Array.isArray(args)) {
    return args === undefined || args === null ? '' : JSON.stringify(args)
  }
  return Object.entries(args as Record<string, unknown>)
    .map(([key, value]) => `${key}=${JSON.stringify(value)}`)
    .join(', ')
}

/** "docker → email.send" when a plugin calls the tool; the agent is implicit. */
export function displayName(call: ToolCall): string {
  const callers = (call.chain ?? []).filter((c) => !c.startsWith('agent:')).map((c) => c.slice(c.indexOf(':') + 1))
  return [...callers, call.name].join(' → ')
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
}

/**
 * Compact 34px tool block: status icon, name, argument preview, status,
 * duration, chevron; expands to the arguments and the result. A dedicated
 * view of the result is shown directly under it.
 */
export function ToolCallBlock({ call, view }: ToolCallBlockProps) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const elapsed = useElapsed(call)
  const name = displayName(call)
  const accent = call.status === 'running' || call.status === 'awaiting'
  const expandable = call.status !== 'running'
  const hasView = view !== undefined && view !== null

  const header = (
    <>
      <span className="flex-none [&_svg]:size-3.5">{ICONS[call.status]}</span>
      <span className="font-semibold">{name}</span>
      <span className="min-w-0 flex-1 truncate text-muted-foreground">{previewArgs(call.args)}</span>
      {call.status === 'running' && call.progress !== undefined && (
        <span
          className="flex-none font-sans text-[12px] text-primary"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={call.progress}
          aria-label={t('tool.progress', { name })}
        >
          {t('tool.percent', { percent: call.progress })}
        </span>
      )}
      <span className={cn('flex-none font-sans text-[12px]', accent && 'text-primary')}>
        {t(`tool.status.${call.status}`)}
      </span>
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
          aria-label={t('tool.details', { name })}
          className="flex h-[34px] w-full cursor-pointer items-center gap-2.5 rounded-md px-2.5 text-left hover:bg-accent"
        >
          {header}
          <ChevronDown aria-hidden className={cn('size-3.5 flex-none transition-transform', open && 'rotate-180')} />
        </CollapsibleTrigger>
      ) : (
        <div className="flex h-[34px] items-center gap-2.5 px-2.5" role="group" aria-label={name}>
          {header}
        </div>
      )}
      <CollapsibleContent className="border-t">
        <dl className="flex flex-col gap-2 p-3">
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
