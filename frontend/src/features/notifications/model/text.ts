import type { TFunction } from 'i18next'
import { formatAmount } from '@/shared/lib/format'
import type { NotificationEntry } from '../api/notifications'

export type Kind = 'validation' | 'budget' | 'plugin' | 'task' | 'other'

export function kindOf(entry: NotificationEntry): Kind {
  switch (entry.source) {
    case 'validation':
    case 'budget':
      return entry.source
    default:
      if (entry.source.startsWith('plugin')) {
        return 'plugin'
      }
      return entry.source === 'tasks' ? 'task' : 'other'
  }
}

function params(entry: NotificationEntry, locale: string): Record<string, string> {
  const p: Record<string, string> = {}
  for (const [key, value] of Object.entries(entry.params ?? {})) {
    p[key] = value ?? ''
  }
  const currency = p['currency'] ?? ''
  if (currency !== '') {
    for (const key of ['spent', 'limit']) {
      const amount = Number(p[key])
      if (p[key] !== undefined && !Number.isNaN(amount)) {
        p[key] = formatAmount(amount, currency, locale)
      }
    }
  }
  return p
}

type Translate = (key: string, params?: Record<string, string>) => string

/**
 * Title and subtitle of a notification, from its code. The native
 * notification never shows the parameters of a validation (tool, target):
 * only that an action waits.
 */
export function notificationText(
  t: TFunction,
  exists: (key: string) => boolean,
  locale: string,
  entry: NotificationEntry,
): { title: string; body: string; native: string } {
  const tr = t as unknown as Translate
  const base = `notifications.code.${entry.code}`
  const p = params(entry, locale)
  if (!exists(`${base}.title`)) {
    return { title: t('notifications.unknown', { code: entry.code }), body: '', native: '' }
  }
  const body = exists(`${base}.body`) ? tr(`${base}.body`, p) : ''
  const native = exists(`${base}.native`) ? tr(`${base}.native`) : body
  return { title: tr(`${base}.title`, p), body, native }
}
