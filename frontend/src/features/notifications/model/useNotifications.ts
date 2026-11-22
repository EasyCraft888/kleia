import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'
import { useTranslation } from '@/shared/i18n'
import {
  listNotifications,
  markAllRead,
  markRead,
  onNotificationAdded,
  onNotificationOpened,
  onNotificationsChanged,
  showNative,
  type NotificationEntry,
} from '../api/notifications'
import { notificationText } from './text'
import { logger } from '@/shared/logging'

export interface Notifications {
  entries: readonly NotificationEntry[]
  pendingValidations: number
  unread: number
  markAllRead: () => void
  open: (entry: NotificationEntry) => void
}

/**
 * The notification centre. A new notification is shown as a toast when the
 * window has the focus, otherwise as a native notification written in the
 * user's language.
 */
export function useNotifications(onOpen: (entry: NotificationEntry) => void): Notifications {
  const { t, i18n } = useTranslation()
  const [entries, setEntries] = useState<readonly NotificationEntry[]>([])

  useEffect(() => {
    const reload = () => {
      listNotifications()
        .then(setEntries)
        .catch((error: unknown) => {
          logger.error('notifications:', error)
        })
    }
    reload()
    const offChanged = onNotificationsChanged(reload)
    const offOpened = onNotificationOpened(onOpen)
    const offAdded = onNotificationAdded((entry) => {
      const text = notificationText(t, (key) => i18n.exists(key), i18n.language, entry)
      if (document.hasFocus()) {
        // A pending validation already opens its dialog.
        if (entry.source !== 'validation') {
          toast(text.title, { description: text.body })
        }
      } else {
        void showNative(entry.id, text.title, text.native)
      }
    })
    return () => {
      offChanged()
      offOpened()
      offAdded()
    }
  }, [t, i18n, onOpen])

  const open = useCallback(
    (entry: NotificationEntry) => {
      void markRead(entry.id)
      onOpen(entry)
    },
    [onOpen],
  )

  return {
    entries,
    pendingValidations: entries.filter((e) => e.source === 'validation').length,
    unread: entries.filter((e) => !e.read).length,
    markAllRead: () => {
      void markAllRead()
    },
    open,
  }
}
