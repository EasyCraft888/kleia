import { useCallback, useEffect, useRef, useState } from 'react'
import type { ProviderView } from '../api/settings'

/**
 * The connection test of a provider's card (F1-4). A testable provider with
 * no result yet is tested once when its card opens, and again only when its
 * address or key changes: a test that fails to answer is not repeated on
 * its own. `onTest` runs the test and reloads the settings, which then hold
 * its result.
 */
export function useConnectionTest(
  provider: ProviderView,
  testable: boolean,
  onTest: (id: string) => Promise<boolean>,
): { testing: boolean; test: () => void } {
  const [testing, setTesting] = useState(false)
  const mounted = useRef(true)
  const tested = useRef<string | undefined>(undefined)
  const { id } = provider

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const test = useCallback(() => {
    setTesting(true)
    // onTest reports its own failure (the settings' run keeps it).
    void onTest(id)
      .catch(() => false)
      .finally(() => {
        if (mounted.current) setTesting(false)
      })
  }, [id, onTest])

  const revision = `${id}|${provider.baseUrl ?? ''}|${provider.keyMasked ?? ''}`
  const untested = provider.lastTest === undefined || provider.lastTest === null
  useEffect(() => {
    if (!testable || !untested || tested.current === revision) {
      return
    }
    tested.current = revision
    test()
  }, [testable, untested, revision, test])

  return { testing, test }
}
