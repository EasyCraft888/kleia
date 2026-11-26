import { useCallback, useEffect, useState } from 'react'

export interface Loaded<T> {
  data: T | undefined
  /** The last failure, loading or saving; undefined once a load succeeds. */
  error: unknown
  setError: (error: unknown) => void
  reload: () => void
}

/** Loads data for a tab, again whenever `load` changes or `reload` is called. */
export function useLoaded<T>(load: () => Promise<T>): Loaded<T> {
  const [data, setData] = useState<T | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const [seq, setSeq] = useState(0)
  useEffect(() => {
    let active = true
    load()
      .then((value) => {
        if (active) {
          setData(value)
          setError(undefined)
        }
      })
      .catch((failure: unknown) => {
        if (active) {
          setError(failure)
        }
      })
    return () => {
      active = false
    }
  }, [load, seq])
  const reload = useCallback(() => {
    setSeq((n) => n + 1)
  }, [])
  return { data, error, setError, reload }
}
