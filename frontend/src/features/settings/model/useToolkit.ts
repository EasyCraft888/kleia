import { useCallback, useEffect, useRef, useState } from 'react'
import { getToolkit, toolkitHealth, type ToolkitHealthView, type ToolkitView } from '../api/toolkit'

/**
 * The saved toolkit's state; checking until the probe returns: its gateway
 * does not answer, serves an API revision older than this Kleia needs,
 * refuses the key, or is ready.
 */
export type ToolkitHealth = 'checking' | 'unreachable' | 'outdated' | 'unauthorized' | 'ready'

/** The "Update the toolkit" paragraph of the user guide (docs/user/toolkit.md). */
export const TOOLKIT_UPDATE_GUIDE = 'toolkit#update-the-toolkit'

/** An outdated toolkit: its version ('' when it reports none) and the API revision this Kleia needs. */
export interface ToolkitRevision {
  serverVersion: string
  requiredRevision: number
}

function healthOf(view: ToolkitHealthView): ToolkitHealth {
  return view.state === 'ready' || view.state === 'unauthorized' || view.state === 'outdated'
    ? view.state
    : 'unreachable'
}

function revisionOf(view: ToolkitHealthView): ToolkitRevision | undefined {
  return view.state === 'outdated'
    ? { serverVersion: view.serverVersion ?? '', requiredRevision: view.requiredRevision ?? 0 }
    : undefined
}

export interface ToolkitState {
  view: ToolkitView | undefined
  health: ToolkitHealth
  /** What the detail line of an outdated toolkit names; undefined otherwise. */
  revision: ToolkitRevision | undefined
  /** Error of the last action, from its backend code. */
  failure: unknown
  /** Runs an action then reloads and probes again; the error, if any, is kept in `failure`. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
}

/**
 * The Kleia toolkit section. The health probe runs apart from the view: the
 * section shows and saves at once, whatever the probe does, and the reply
 * of a probe older than the last one is dropped.
 */
export function useToolkit(): ToolkitState {
  const [view, setView] = useState<ToolkitView | undefined>(undefined)
  const [health, setHealth] = useState<ToolkitHealth>('checking')
  const [revision, setRevision] = useState<ToolkitRevision | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)
  const generation = useRef(0)

  const reload = useCallback(() => {
    getToolkit().then(setView).catch(setFailure)
    const mine = ++generation.current
    const answered = (h: ToolkitHealth, r?: ToolkitRevision) => {
      if (generation.current === mine) {
        setHealth(h)
        setRevision(r)
      }
    }
    toolkitHealth()
      .then((h) => {
        answered(healthOf(h), revisionOf(h))
      })
      .catch(() => {
        answered('unreachable')
      })
  }, [])

  useEffect(() => {
    reload()
  }, [reload])

  const run = useCallback(
    async (action: () => Promise<unknown>) => {
      setFailure(undefined)
      try {
        await action()
        setHealth('checking')
        reload()
        return true
      } catch (error: unknown) {
        setFailure(error)
        return false
      }
    },
    [reload],
  )

  return { view, health, revision, failure, run }
}
