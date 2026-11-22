import { useCallback, useEffect, useState } from 'react'
import { deleteMemory, listMemories, type Memory } from '../api/memory'

export interface MemoriesState {
  /** undefined until the first list arrives. */
  memories: readonly Memory[] | undefined
  /** The last failure, until the next success. */
  error: unknown
  remove: (id: string) => void
}

/** The memory list; a deletion, failed or not, reloads it. */
export function useMemories(): MemoriesState {
  const [memories, setMemories] = useState<readonly Memory[] | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    listMemories()
      .then(setMemories)
      .catch((err: unknown) => {
        setError(err)
      })
  }, [])

  useEffect(reload, [reload])

  const remove = useCallback(
    (id: string) => {
      deleteMemory(id)
        .then(() => {
          setError(undefined)
        })
        .catch((err: unknown) => {
          setError(err)
        })
        .finally(reload)
    },
    [reload],
  )

  return { memories, error, remove }
}
