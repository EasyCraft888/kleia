import { Events } from '@wailsio/runtime'
import type { NotificationEntry } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as NotificationCenter from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/notificationcenter'

export type { NotificationEntry }

export async function listNotifications(): Promise<NotificationEntry[]> {
  return (await NotificationCenter.List()) ?? []
}

export async function markRead(id: string): Promise<void> {
  await NotificationCenter.MarkRead(id)
}

export async function markAllRead(): Promise<void> {
  await NotificationCenter.MarkAllRead()
}

/** Shows a system notification, written by the interface in the user's language. */
export async function showNative(id: string, title: string, body: string): Promise<void> {
  await NotificationCenter.ShowNative(id, title, body)
}

export function onNotificationsChanged(listener: () => void): () => void {
  return Events.On('notifications:changed', listener)
}

function isEntry(value: unknown): value is NotificationEntry {
  return typeof value === 'object' && value !== null && 'id' in value && 'code' in value
}

/** A new notification. */
export function onNotificationAdded(listener: (entry: NotificationEntry) => void): () => void {
  return Events.On('notifications:added', (event) => {
    if (isEntry(event.data)) {
      listener(event.data)
    }
  })
}

/** A native notification was clicked. */
export function onNotificationOpened(listener: (entry: NotificationEntry) => void): () => void {
  return Events.On('notifications:opened', (event) => {
    if (isEntry(event.data)) {
      listener(event.data)
    }
  })
}
