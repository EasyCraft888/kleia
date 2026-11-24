import { useCallback, useEffect, useRef, useState } from 'react'
import { listSchedules, onSchedulesChanged } from '../api/schedules'
import { orderSchedules, type ScheduleLine } from './order'

export type SchedulesState =
  | { status: 'loading' }
  | { status: 'loaded'; lines: ScheduleLine[] }
  | { status: 'failed'; error: unknown }

/** What an action of the user ended with. */
export type Outcome = { ok: true } | { ok: false; error: unknown }

/**
 * The live schedules, read again on each change Kleia signals
 * (schedules:changed), on focus, and after every action of the user; `act`
 * runs one and resolves to its outcome, a refusal included.
 */
export function useSchedules(): {
  schedules: SchedulesState
  act: (action: () => Promise<unknown>) => Promise<Outcome>
} {
  const [schedules, setSchedules] = useState<SchedulesState>({ status: 'loading' })
  const generation = useRef(0)
  const refresh = useCallback(() => {
    const current = ++generation.current
    listSchedules()
      .then((views) => {
        if (current === generation.current) {
          setSchedules({ status: 'loaded', lines: orderSchedules(views) })
        }
      })
      .catch((e: unknown) => {
        if (current === generation.current) {
          setSchedules({ status: 'failed', error: e })
        }
      })
  }, [])
  useEffect(() => {
    // A fetch still in flight when the panel closes is dropped.
    const fetches = generation
    refresh()
    const off = onSchedulesChanged(refresh)
    return () => {
      off()
      fetches.current++
    }
  }, [refresh])
  const act = useCallback(
    async (action: () => Promise<unknown>): Promise<Outcome> => {
      try {
        await action()
        return { ok: true }
      } catch (error: unknown) {
        return { ok: false, error }
      } finally {
        refresh()
      }
    },
    [refresh],
  )
  return { schedules, act }
}
