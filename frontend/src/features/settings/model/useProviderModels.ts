import { useCallback, useEffect, useState } from 'react'
import { providerModels } from '../api/settings'

export type ProviderModelsState =
  | { status: 'idle' }
  | { status: 'loading' }
  | { status: 'ready'; models: readonly string[] }
  | { status: 'error'; error: unknown }

/**
 * The models a provider's server offers. `enabled` false (a key is missing)
 * asks nothing; `revision` changes when the provider's address or key
 * changes, and asks again.
 */
export function useProviderModels(
  id: string,
  enabled: boolean,
  revision: string,
): ProviderModelsState & { retry: () => void } {
  const [attempt, setAttempt] = useState(0)
  // The answer, tagged with the request it answers: a newer request shows
  // as loading until its own answer comes.
  const [answer, setAnswer] = useState<{ request: string; state: ProviderModelsState } | undefined>(undefined)
  const request = `${id}\u0000${revision}\u0000${String(attempt)}`

  useEffect(() => {
    if (!enabled) {
      return
    }
    let current = true
    providerModels(id)
      .then((models) => {
        if (current) setAnswer({ request, state: { status: 'ready', models } })
      })
      .catch((error: unknown) => {
        if (current) setAnswer({ request, state: { status: 'error', error } })
      })
    return () => {
      current = false
    }
  }, [id, enabled, request])

  const retry = useCallback(() => {
    setAttempt((n) => n + 1)
  }, [])

  const state: ProviderModelsState = !enabled
    ? { status: 'idle' }
    : answer?.request === request
      ? answer.state
      : { status: 'loading' }
  return { ...state, retry }
}
