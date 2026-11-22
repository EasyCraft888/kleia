import { useCallback, useEffect, useRef, useState } from 'react'
import { toAppError, type AppError } from '@/shared/errors'
import { onPicking, pickFiles, removeAttachment } from '../api/chat'
import { attached, toChip, type Chip } from './attachments'
import type { Attachment } from './thread'

export interface Attachments {
  chips: readonly Chip[]
  /** Error of the dialog or of a removal. */
  failure: AppError | undefined
  /** A dialog is open or its files are being registered: one pick at a time. */
  picking: boolean
  /** Opens the native dialog; the files picked are added in order. */
  pick: () => void
  /** Removes a chip; an attached file is freed. */
  remove: (key: string) => void
  /**
   * Sends the attached files through `deliver`; the chips are cleared once
   * it succeeds and kept when it fails, for the user to retry or remove.
   */
  send: (deliver: (files: Attachment[]) => Promise<boolean>) => void
}

function free(attachments: readonly Attachment[]): void {
  for (const a of attachments) {
    // Best effort: a registration left behind is deleted when Kleia quits.
    removeAttachment(a.id, a.name).catch(() => undefined)
  }
}

/**
 * The attachments of the message being written (E17-4). The files picked
 * show loading once the dialog closes (the picking event of their batch),
 * then attached or refused one by one. They belong to `scope`, the
 * conversation being written to: when it changes, or the composer goes
 * away, the files held are freed and the chips emptied.
 */
export function useAttachments(scope: unknown): Attachments {
  const [chips, setChips] = useState<readonly Chip[]>([])
  const [failure, setFailure] = useState<unknown>(undefined)
  const [pickingCount, setPickingCount] = useState(0)
  const chipsRef = useRef(chips)
  const pending = useRef(new Set<string>())
  // Ids of a message being sent: never freed under it.
  const sending = useRef(new Set<string>())
  const generation = useRef(0)
  const batches = useRef(0)

  useEffect(() => {
    chipsRef.current = chips
  }, [chips])

  useEffect(
    () =>
      onPicking(({ batch, names }) => {
        if (pending.current.has(batch)) {
          setChips((previous) => [
            ...previous,
            ...names.map((name, i): Chip => ({ key: `${batch}:${String(i)}`, state: 'loading', name })),
          ])
        }
      }),
    [],
  )

  // Another conversation, or the composer unmounted: free what is held.
  useEffect(() => {
    const box = chipsRef
    const inFlight = sending.current
    const counter = generation
    return () => {
      counter.current++
      free(attached(box.current).filter((a) => !inFlight.has(a.id)))
      setChips([])
      setFailure(undefined)
    }
  }, [scope])

  const pick = useCallback(() => {
    batches.current++
    const batch = `pick-${String(batches.current)}`
    const at = generation.current
    pending.current.add(batch)
    setPickingCount((n) => n + 1)
    setFailure(undefined)
    const accepted = attached(chipsRef.current).map((a) => a.id)
    const ofBatch = (c: Chip) => c.key.startsWith(`${batch}:`)
    pickFiles(batch, accepted)
      .then((results) => {
        const fresh = results.map((r, i) => toChip(`${batch}:${String(i)}`, r))
        if (at !== generation.current) {
          // Picked for a conversation the user has left.
          free(attached(fresh))
          return
        }
        setChips((previous) => [...previous.filter((c) => !ofBatch(c)), ...fresh])
      })
      .catch((error: unknown) => {
        setFailure(error)
        setChips((previous) => previous.filter((c) => !ofBatch(c)))
      })
      .finally(() => {
        pending.current.delete(batch)
        setPickingCount((n) => n - 1)
      })
  }, [])

  const remove = useCallback((key: string) => {
    const chip = chipsRef.current.find((c) => c.key === key)
    setChips((previous) => previous.filter((c) => c.key !== key))
    if (chip?.state === 'ready') {
      removeAttachment(chip.attachment.id, chip.attachment.name).catch(setFailure)
    }
  }, [])

  const send = useCallback((deliver: (files: Attachment[]) => Promise<boolean>) => {
    const keys = new Set(chipsRef.current.map((c) => c.key))
    const files = attached(chipsRef.current)
    const at = generation.current
    files.forEach((a) => sending.current.add(a.id))
    setFailure(undefined)
    void deliver(files).then((sent) => {
      files.forEach((a) => sending.current.delete(a.id))
      if (at !== generation.current) {
        // Refused after the user left the conversation: nobody shows them.
        if (!sent) {
          free(files)
        }
        return
      }
      if (sent) {
        setChips((previous) => previous.filter((c) => !keys.has(c.key)))
      }
    })
  }, [])

  return {
    chips,
    failure: failure === undefined ? undefined : toAppError(failure),
    picking: pickingCount > 0,
    pick,
    remove,
    send,
  }
}
