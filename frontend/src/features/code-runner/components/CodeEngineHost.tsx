import { useEffect, useRef } from 'react'
import { useTranslation } from '@/shared/i18n'
import { logger } from '@/shared/logging'
import { createIsolatedFrame } from '@/shared/sandbox'
import {
  codeQueue,
  completeCodeRun,
  confirmCodeRunStopped,
  onCodeRunsChanged,
  takeCodeRun,
  type CodeRunView,
} from '../api/codeRuns'
import { loadPyodideAssets } from '../model/assets'
import { CodeEngine, type EngineDeps } from '../model/engine'
import { sources } from '../model/sources'

export interface CodeEngineHostProps {
  /** Replaces how the engine is built (tests). */
  deps?: Omit<EngineDeps, 'createFrame'> & { createFrame?: EngineDeps['createFrame'] }
}

/**
 * The engine of code.run (ADR 0087), mounted once by the shell: it takes the
 * runs the core queues, runs each in a fresh interpreter of a hidden
 * isolated frame, hands the result back, and destroys an interpreter the
 * core stops. Only this document talks to the core; the frames never do.
 */
export function CodeEngineHost({ deps }: CodeEngineHostProps) {
  const { t } = useTranslation()
  const container = useRef<HTMLDivElement>(null)
  const title = t('codeRun.engineFrame')

  useEffect(() => {
    const host = container.current
    if (host === null) {
      return
    }
    const engine = new CodeEngine({
      createFrame: () => createIsolatedFrame(host, sources.frame, title),
      loadAssets: () => loadPyodideAssets(),
      sources,
      ...deps,
    })
    const taken = new Set<string>()

    const execute = async (run: CodeRunView) => {
      const result = await engine.run(run)
      if (result.stopped) {
        await confirmCodeRunStopped(run.id)
        return
      }
      await completeCodeRun(run.id, {
        outcome: result.outcome,
        output: result.output,
        value: result.value,
        error: result.error,
        files: result.files,
        unnamed: result.unnamed,
        unavailable: result.unavailable,
      })
    }

    const drain = async () => {
      const queue = await codeQueue()
      for (const id of queue.stops) {
        engine.stop(id)
      }
      for (const run of queue.runs) {
        if (taken.has(run.id)) {
          continue
        }
        taken.add(run.id)
        try {
          await takeCodeRun(run.id)
        } catch {
          continue // the core withdrew it
        }
        execute(run)
          .catch((error: unknown) => {
            logger.warn('code run', run.id, error)
          })
          .finally(() => {
            taken.delete(run.id)
          })
      }
    }
    const report = (error: unknown) => {
      logger.warn('code runs', error)
    }
    const stop = onCodeRunsChanged(() => {
      drain().catch(report)
    })
    drain().catch(report)
    return () => {
      stop()
      engine.dispose()
    }
  }, [deps, title])

  return <div ref={container} hidden aria-hidden="true" />
}
