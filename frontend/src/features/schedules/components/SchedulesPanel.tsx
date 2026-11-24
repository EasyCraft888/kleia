import { useEffect, useRef, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { cancelSchedule, createReminderAt, createReminderCron, dismissSchedule, runSchedule } from '../api/schedules'
import type { ScheduleLine } from '../model/order'
import { useSchedules } from '../model/useSchedules'
import { ReminderForm } from './ReminderForm'
import { ScheduleList } from './ScheduleList'

/** A schedule to show on arrival (a click on its notification); seq re-arms it. */
export interface ScheduleRequest {
  id: string
  seq: number
}

export interface SchedulesPanelProps {
  request?: ScheduleRequest | undefined
  onOpenConversation: (id: string) => void
  /** Opens the user guide on the schedules page. */
  onOpenGuide?: (() => void) | undefined
}

/**
 * Content of the side panel for the schedules: the reminder form, then one
 * list, live with every change Kleia signals. Every action acts at once,
 * without confirmation. A request marks its line current until the next
 * click or key press in the panel.
 */
export function SchedulesPanel({ request, onOpenConversation, onOpenGuide }: SchedulesPanelProps) {
  const { t } = useTranslation()
  const { schedules, act } = useSchedules()
  const [error, setError] = useState<unknown>(undefined)
  const [highlighted, setHighlighted] = useState<string | undefined>(undefined)
  const handled = useRef<number | undefined>(undefined)
  const lines = schedules.status === 'loaded' ? schedules.lines : undefined
  useEffect(() => {
    if (request === undefined || lines === undefined || handled.current === request.seq) {
      return
    }
    handled.current = request.seq
    setHighlighted(lines.some((l) => l.id === request.id) ? request.id : undefined)
  }, [request, lines])

  const onAction = (action: (id: string) => Promise<void>) => (line: ScheduleLine) => {
    setError(undefined)
    void act(() => action(line.id)).then((outcome) => {
      if (!outcome.ok) {
        setError(outcome.error)
      }
    })
  }
  const clear = () => {
    setHighlighted(undefined)
  }

  let body
  switch (schedules.status) {
    case 'loading':
      body = <p className="px-3 py-2 text-muted-foreground">{t('schedules.loading')}</p>
      break
    case 'failed':
      body = (
        <p className="px-3 py-2 text-primary">
          <ErrorMessage error={schedules.error} />
        </p>
      )
      break
    case 'loaded':
      body =
        schedules.lines.length === 0 ? (
          <p className="px-3 py-2 text-muted-foreground">{t('schedules.none')}</p>
        ) : (
          <ScheduleList
            lines={schedules.lines}
            highlighted={highlighted}
            onRun={onAction(runSchedule)}
            onDismiss={onAction(dismissSchedule)}
            onCancel={onAction(cancelSchedule)}
            onOpenConversation={onOpenConversation}
          />
        )
  }
  return (
    <div className="flex flex-col" onClickCapture={clear} onKeyDownCapture={clear}>
      <ReminderForm
        onAddAt={(text, at) => act(() => createReminderAt(text, at))}
        onAddCron={(text, cron) => act(() => createReminderCron(text, cron))}
        onOpenGuide={onOpenGuide}
      />
      {error !== undefined && (
        <p className="px-3 pt-2 text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      {body}
    </div>
  )
}
