import { useEffect, useRef } from 'react'
import { logger } from '@/shared/logging'
import { getSetupStatus } from '../api/setup'

/**
 * Asks once, at startup, whether the setup wizard opens (E38-15), and calls
 * `open` when it does: no model to chat with or a capability with no
 * provider, and the user never went through the wizard.
 */
export function useSetupAtStartup(open: () => void): void {
  const opener = useRef(open)
  useEffect(() => {
    opener.current = open
  }, [open])
  useEffect(() => {
    let live = true
    getSetupStatus()
      .then((status) => {
        if (live && status.needed) {
          opener.current()
        }
      })
      .catch((error: unknown) => {
        logger.error('setup:', error)
      })
    return () => {
      live = false
    }
  }, [])
}
