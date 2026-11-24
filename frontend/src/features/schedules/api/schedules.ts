import { Events } from '@wailsio/runtime'
import type { ScheduleView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as SchedulesService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/schedulesservice'

export type { ScheduleView }

// Direct actions of the user on the schedules: no assistant, no validation.
// A refusal rejects with an error code (schedule.cron_invalid,
// schedule.time_past, schedule.time_nonexistent, schedule.time_invalid,
// schedule.state, schedule.job_pending).

/** The schedules not cancelled, in no particular order. */
export async function listSchedules(): Promise<ScheduleView[]> {
  return (await SchedulesService.List()) ?? []
}

/** Creates a one-shot reminder at a local wall time, sent as typed. */
export async function createReminderAt(text: string, at: string): Promise<void> {
  await SchedulesService.CreateReminderAt(text, at)
}

/** Creates a reminder repeating on a cron expression, sent as typed. */
export async function createReminderCron(text: string, cron: string): Promise<void> {
  await SchedulesService.CreateReminderCron(text, cron)
}

export async function cancelSchedule(id: string): Promise<void> {
  await SchedulesService.Cancel(id)
}

export async function dismissSchedule(id: string): Promise<void> {
  await SchedulesService.Dismiss(id)
}

export async function runSchedule(id: string): Promise<void> {
  await SchedulesService.Run(id)
}

/**
 * Calls `listener` when the schedules may have changed: the backend signals
 * every write (the screen, the loops, the assistant); the window getting the
 * focus back reads them again too.
 */
export function onSchedulesChanged(listener: () => void): () => void {
  const off = Events.On('schedules:changed', listener)
  window.addEventListener('focus', listener)
  return () => {
    off()
    window.removeEventListener('focus', listener)
  }
}
