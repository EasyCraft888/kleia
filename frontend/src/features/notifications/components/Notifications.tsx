import { useNotifications } from '../model/useNotifications'
import type { NotificationEntry } from '../api/notifications'
import { NotificationCenter } from './NotificationCenter'

export interface NotificationsProps {
  /** Opens the target of a notification (conversation or view). */
  onOpen: (entry: NotificationEntry) => void
  onOpenSettings: () => void
}

/** Bell, notification centre, toasts and native notifications. */
export function Notifications({ onOpen, onOpenSettings }: NotificationsProps) {
  const { entries, pendingValidations, markAllRead, open } = useNotifications(onOpen)
  return (
    <NotificationCenter
      entries={entries}
      pendingValidations={pendingValidations}
      onOpen={open}
      onMarkAllRead={markAllRead}
      onOpenSettings={onOpenSettings}
    />
  )
}
