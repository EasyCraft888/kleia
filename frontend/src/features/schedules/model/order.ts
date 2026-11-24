import type { ScheduleView } from '../api/schedules'

/** A line of the schedules panel: a schedule and its due time. */
export interface ScheduleLine {
  id: string
  kind: 'reminder' | 'agent_turn'
  text: string
  cron?: string
  due: Date
  phase: 'pending' | 'missed' | 'fired'
  conversation?: string
}

const PHASES: readonly string[] = ['pending', 'missed', 'fired']

function line(view: ScheduleView): ScheduleLine | undefined {
  const due = new Date(view.nextDue)
  if (Number.isNaN(due.getTime()) || !PHASES.includes(view.phase)) {
    return undefined
  }
  return {
    id: view.id,
    kind: view.kind === 'agent_turn' ? 'agent_turn' : 'reminder',
    text: view.text,
    due,
    phase: view.phase as ScheduleLine['phase'],
    ...(view.cron === undefined || view.cron === '' ? {} : { cron: view.cron }),
    ...(view.conversation === undefined || view.conversation === '' ? {} : { conversation: view.conversation }),
  }
}

/**
 * The lines of the panel: the missed and delivered ones first, the oldest
 * due time first, then the upcoming ones, the soonest first. A line Kleia
 * sent unreadable is left out.
 */
export function orderSchedules(views: readonly ScheduleView[]): ScheduleLine[] {
  const lines = views.map(line).filter((l) => l !== undefined)
  const byDue = (a: ScheduleLine, b: ScheduleLine) => a.due.getTime() - b.due.getTime() || a.id.localeCompare(b.id)
  const past = lines.filter((l) => l.phase !== 'pending').sort(byDue)
  const upcoming = lines.filter((l) => l.phase === 'pending').sort(byDue)
  return [...past, ...upcoming]
}
