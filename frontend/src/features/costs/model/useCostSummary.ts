import { useEffect, useState } from 'react'
import { onCostsChanged, summary, type CostSummary } from '../api/costs'

export interface CostSummaryState {
  summary: CostSummary | undefined
  failure: unknown
}

/**
 * The costs of a month ("": the current one), fetched on mount, on a month
 * change and whenever the backend signals new usage.
 */
export function useCostSummary(month: string): CostSummaryState {
  const [state, setState] = useState<CostSummaryState>({ summary: undefined, failure: undefined })
  useEffect(() => {
    let live = true
    const load = () => {
      summary(month)
        .then((s) => {
          if (live) {
            setState({ summary: s, failure: undefined })
          }
        })
        .catch((failure: unknown) => {
          if (live) {
            setState((prev) => ({ ...prev, failure }))
          }
        })
    }
    load()
    const off = onCostsChanged(load)
    return () => {
      live = false
      off()
    }
  }, [month])
  return state
}
