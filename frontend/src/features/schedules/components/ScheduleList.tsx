import { useEffect, useRef } from 'react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatDateTime } from '@/shared/lib/format'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import type { ScheduleLine } from '../model/order'

export interface ScheduleListProps {
  lines: readonly ScheduleLine[]
  /** The line marked current, scrolled into view and focused. */
  highlighted?: string | undefined
  onRun: (line: ScheduleLine) => void
  onDismiss: (line: ScheduleLine) => void
  onCancel: (line: ScheduleLine) => void
  onOpenConversation: (id: string) => void
}

/**
 * The schedules, one line each: its text, its local time (the next one of
 * an upcoming cron), its state, and only the actions its state allows.
 */
export function ScheduleList({ lines, highlighted, ...actions }: ScheduleListProps) {
  const { t } = useTranslation()
  const refs = useRef(new Map<string, HTMLLIElement>())
  useEffect(() => {
    if (highlighted === undefined) {
      return
    }
    const item = refs.current.get(highlighted)
    item?.scrollIntoView({ block: 'nearest' })
    item?.focus()
  }, [highlighted])
  return (
    <ul aria-label={t('schedules.list')} className="flex flex-col">
      {lines.map((line) => (
        <li
          key={line.id}
          ref={(el) => {
            if (el === null) {
              refs.current.delete(line.id)
            } else {
              refs.current.set(line.id, el)
            }
          }}
          aria-label={line.text}
          tabIndex={-1}
          aria-current={line.id === highlighted ? 'true' : undefined}
          className={cn(
            'flex flex-col gap-1 border-b px-3 py-2 outline-none',
            line.id === highlighted && 'bg-selected',
          )}
        >
          <Line line={line} {...actions} />
        </li>
      ))}
    </ul>
  )
}

function Line({
  line,
  onRun,
  onDismiss,
  onCancel,
  onOpenConversation,
}: { line: ScheduleLine } & Omit<ScheduleListProps, 'lines' | 'highlighted'>) {
  const { t, i18n } = useTranslation()
  const when = formatDateTime(line.due, i18n.language)
  const upcomingCron = line.cron !== undefined && line.phase === 'pending'
  return (
    <>
      <div className="flex items-start gap-2">
        <p className="line-clamp-2 flex-1">{line.text}</p>
        {line.kind === 'agent_turn' && <Badge variant="outline">{t('schedules.agent')}</Badge>}
        {line.phase === 'missed' && <Badge variant="accent">{t('schedules.phase.missed')}</Badge>}
        {line.phase === 'fired' && <Badge>{t('schedules.phase.fired')}</Badge>}
      </div>
      <div className="flex flex-wrap items-center gap-2 text-[12px] text-muted-foreground">
        {line.cron !== undefined && <code className="font-mono">{line.cron}</code>}
        <span>{upcomingCron ? t('schedules.next', { when }) : when}</span>
      </div>
      <div className="flex flex-wrap gap-2">
        {line.phase === 'missed' && (
          <Button
            size="sm"
            onClick={() => {
              onRun(line)
            }}
          >
            {t('schedules.run')}
          </Button>
        )}
        {line.phase !== 'pending' && (
          <Button
            size="sm"
            onClick={() => {
              onDismiss(line)
            }}
          >
            {t('schedules.dismiss')}
          </Button>
        )}
        {line.phase !== 'fired' && (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              onCancel(line)
            }}
          >
            {t('schedules.cancel')}
          </Button>
        )}
        {line.conversation !== undefined && (
          <Button
            size="sm"
            variant="link"
            onClick={() => {
              if (line.conversation !== undefined) {
                onOpenConversation(line.conversation)
              }
            }}
          >
            {t('schedules.openConversation')}
          </Button>
        )}
      </div>
    </>
  )
}
