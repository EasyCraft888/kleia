import { Lock } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { logger } from '@/shared/logging'
import { lockNow } from '../api/lock'
import { useLock, useLockState } from '../model/useLock'

/**
 * Locks Kleia now, from the sidebar; shown only while a passphrase protects
 * an unlocked Kleia. The turn in progress stops (the backend cancels it).
 */
export function LockControl() {
  const state = useLockState()
  return state?.decision === 'unlocked' ? <LockButton /> : null
}

function LockButton() {
  const { t } = useTranslation()
  const { run } = useLock()
  return (
    <button
      type="button"
      className="flex h-[30px] w-full cursor-pointer items-center gap-2.5 rounded-sm px-2 text-left hover:bg-accent [&_svg]:size-4 [&_svg]:shrink-0"
      onClick={() => {
        run(lockNow).catch((error: unknown) => {
          logger.error('lock: lock now', error)
        })
      }}
    >
      <Lock aria-hidden />
      <span className="min-w-0 flex-1 truncate">{t('lock.control')}</span>
    </button>
  )
}
