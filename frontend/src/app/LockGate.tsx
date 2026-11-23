import type { ReactNode } from 'react'
import { FirstChoice, LockFailure, LockProvider, UnlockScreen, useLock, useLockLanguage } from '@/features/lock'
import { useSystemTheme } from '@/shared/ui/theme'

/**
 * What the window shows for the lock: nothing until it is read, the error
 * with a retry if it cannot be (fail closed), the one-time choice, the
 * unlock form, or the shell once Kleia is open or unlocked.
 */
function Gate({ children }: { children: ReactNode }) {
  const { status } = useLock()
  switch (status.kind) {
    case 'pending':
      return <div aria-busy="true" className="h-screen bg-background" />
    case 'failed':
      return <LockFailure />
    case 'ready':
      switch (status.state.decision) {
        case 'undecided':
          return <FirstChoice />
        case 'locked':
          return <UnlockScreen />
        case 'open':
        case 'unlocked':
          return children
      }
  }
}

/**
 * Wraps the shell in the lock (E21-5, ADR 0042): the shell, and everything
 * it reads, mounts only while Kleia is open or unlocked.
 */
export function LockGate({ children }: { children: ReactNode }) {
  useSystemTheme()
  useLockLanguage()
  return (
    <LockProvider>
      <Gate>{children}</Gate>
    </LockProvider>
  )
}
