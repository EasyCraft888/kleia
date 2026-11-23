import { useCallback, useEffect, useState } from 'react'
import {
  listModels,
  onUsageChanged,
  selection,
  setModel,
  usage,
  type ConversationUsage,
  type ModelEntry,
} from '../api/models'

export interface ModelState {
  models: readonly ModelEntry[]
  current: ModelEntry | null
  usage: ConversationUsage | undefined
  failure: unknown
  /** Sandboxed to remote: the switch waits for the user's confirmation. */
  pending: ModelEntry | null
  choose: (model: ModelEntry) => void
  confirm: () => void
  cancel: () => void
}

/** Model and usage of a conversation, refreshed when they may change. */
export function useModel(conversationId: string | undefined, ensure: () => Promise<string>): ModelState {
  const [models, setModels] = useState<readonly ModelEntry[]>([])
  const [current, setCurrent] = useState<ModelEntry | null>(null)
  const [spent, setSpent] = useState<ConversationUsage | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    listModels().then(setModels).catch(setFailure)
    selection(conversationId).then(setCurrent).catch(setFailure)
    if (conversationId !== undefined) {
      usage(conversationId).then(setSpent).catch(setFailure)
    }
  }, [conversationId])

  useEffect(() => {
    reload()
    return onUsageChanged(reload)
  }, [reload])

  const [pending, setPending] = useState<ModelEntry | null>(null)

  const switchTo = useCallback(
    (model: ModelEntry) => {
      setCurrent(model)
      const target = conversationId === undefined ? ensure() : Promise.resolve(conversationId)
      target.then((id) => setModel(id, model)).catch(setFailure)
    },
    [conversationId, ensure],
  )

  // Leaving the sandboxed model for a remote one sends the history out: ask first.
  const choose = useCallback(
    (model: ModelEntry) => {
      if (current?.sandboxed === true && !model.local) {
        setPending(model)
        return
      }
      switchTo(model)
    },
    [current, switchTo],
  )

  const confirm = useCallback(() => {
    if (pending !== null) {
      setPending(null)
      switchTo(pending)
    }
  }, [pending, switchTo])

  const cancel = useCallback(() => {
    setPending(null)
  }, [])

  // A new conversation has no usage yet.
  return { models, current, usage: conversationId === undefined ? undefined : spent, failure, pending, choose, confirm, cancel }
}
