import { useCallback, useEffect, useState } from 'react'
import {
  getKnowledge,
  IndexerState,
  onKnowledgeProgress,
  onModelDownload,
  type KnowledgeView,
  type ModelDownload,
  type Progress,
} from '../api/knowledge'

export interface KnowledgeState {
  view: KnowledgeView | undefined
  /** The model download in progress, if any. */
  download: ModelDownload | undefined
  /** Error of the last action, from its backend code. */
  failure: unknown
  /** Runs an action then reloads; the error, if any, is kept in `failure`. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
}

/** The semantic search section, kept up to date by the indexer's events. */
export function useKnowledge(): KnowledgeState {
  const [loaded, setView] = useState<KnowledgeView | undefined>(undefined)
  // The last progress event wins over the progress of the last load.
  const [progress, setProgress] = useState<Progress | undefined>(undefined)
  const [download, setDownload] = useState<ModelDownload | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    getKnowledge().then(setView).catch(setFailure)
  }, [])

  useEffect(() => {
    reload()
    const offProgress = onKnowledgeProgress((p) => {
      setProgress(p)
      if (p.state !== IndexerState.Indexing) {
        // A pass that ended has no download left: a failed download sends
        // no event of its own, and must not stay on screen.
        setDownload(undefined)
        reload() // the counts of the sources changed
      }
    })
    const offModel = onModelDownload((d) => {
      setDownload(d.done < d.total ? d : undefined)
      if (d.done >= d.total) {
        reload()
      }
    })
    return () => {
      offProgress()
      offModel()
    }
  }, [reload])

  const run = useCallback(
    async (action: () => Promise<unknown>) => {
      setFailure(undefined)
      try {
        await action()
        reload()
        return true
      } catch (error: unknown) {
        setFailure(error)
        return false
      }
    },
    [reload],
  )

  const view = loaded === undefined || progress === undefined ? loaded : { ...loaded, progress }
  return { view, download, failure, run }
}
