import { Bell, CircleDollarSign, ListChecks, Puzzle, ShieldCheck } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatListDate } from '@/shared/lib/format'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import type { NotificationEntry } from '../api/notifications'
import { kindOf, notificationText, type Kind } from '../model/text'

const ICONS: Record<Kind, ReactNode> = {
  validation: <ShieldCheck aria-hidden />,
  budget: <CircleDollarSign aria-hidden />,
  plugin: <Puzzle aria-hidden />,
  task: <ListChecks aria-hidden />,
  other: <Bell aria-hidden />,
}

const ACCENT: ReadonlySet<Kind> = new Set(['validation', 'plugin'])

/** Views that move the focus onto the opened entry's target themselves. */
const FOCUSING_VIEWS: ReadonlySet<string> = new Set(['schedules'])

export interface NotificationCenterProps {
  entries: readonly NotificationEntry[]
  pendingValidations: number
  onOpen: (entry: NotificationEntry) => void
  onMarkAllRead: () => void
  onOpenSettings: () => void
  /** Reference date (tests). */
  now?: Date
}

function Row({ entry, now, onOpen }: { entry: NotificationEntry; now: Date; onOpen: () => void }) {
  const { t, i18n } = useTranslation()
  const kind = kindOf(entry)
  const text = notificationText(t, (key) => i18n.exists(key), i18n.language, entry)
  const action = {
    validation: { label: t('notifications.action.review'), variant: 'primary' as const },
    budget: { label: t('notifications.action.viewCosts'), variant: 'secondary' as const },
    plugin: { label: t('notifications.action.reconnect'), variant: 'secondary' as const },
    task: { label: t('notifications.action.open'), variant: 'secondary' as const },
    other: { label: t('notifications.action.open'), variant: 'secondary' as const },
  }[kind]
  return (
    <li className="flex gap-3 border-b px-4 py-3 last:border-b-0">
      <span className={cn('mt-0.5 flex-none [&_svg]:size-4', ACCENT.has(kind) && 'text-primary')}>{ICONS[kind]}</span>
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline gap-2">
          <span className="min-w-0 flex-1 truncate font-semibold">{text.title}</span>
          <span className="flex-none text-[11px] text-muted-foreground">
            {formatListDate(new Date(entry.at), now, i18n.language)}
          </span>
          {!entry.read && (
            <span role="img" aria-label={t('notifications.unread')} className="size-[7px] flex-none rounded-full bg-primary" />
          )}
        </div>
        {text.body !== '' && <div className="truncate text-[12px] text-foreground/66">{text.body}</div>}
        <Button size="sm" variant={action.variant} className="mt-2" onClick={onOpen}>
          {action.label}
        </Button>
      </div>
    </li>
  )
}

/** Bell of the sidebar and its 420px notification popover (screen 2a). */
export function NotificationCenter({
  entries,
  pendingValidations,
  onOpen,
  onMarkAllRead,
  onOpenSettings,
  now = new Date(),
}: NotificationCenterProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  // Opening an entry of a view that focuses its own target (the schedules
  // panel focuses the line) keeps the focus there; any other entry gives it
  // back to the bell, as closing the centre does.
  const leaving = useRef(false)
  const [filter, setFilter] = useState<'all' | 'validations'>('all')
  const shown = filter === 'all' ? entries : entries.filter((e) => kindOf(e) === 'validation')
  const bellLabel =
    pendingValidations > 0 ? t('shell.notificationsPending', { count: pendingValidations }) : t('shell.notifications')

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={bellLabel} className="relative">
          <Bell aria-hidden className="size-4" />
          {pendingValidations > 0 && (
            <Badge variant="count" aria-hidden className="absolute top-0.5 right-px">
              {pendingValidations}
            </Badge>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-[420px] bg-card"
        aria-label={t('notifications.title')}
        onCloseAutoFocus={(e) => {
          if (leaving.current) {
            leaving.current = false
            e.preventDefault()
          }
        }}
      >
        <div className="flex items-center gap-2 px-4 pt-3.5 pb-2">
          <h2 className="mr-auto text-[16px] font-semibold">{t('notifications.title')}</h2>
          <Button size="sm" variant="link" onClick={onMarkAllRead}>
            {t('notifications.markAllRead')}
          </Button>
        </div>
        <div className="px-4 pb-2">
          <ToggleGroup
            type="single"
            aria-label={t('notifications.filter')}
            value={filter}
            onValueChange={(value) => {
              if (value === 'all' || value === 'validations') {
                setFilter(value)
              }
            }}
          >
            <ToggleGroupItem value="all">{t('notifications.all')}</ToggleGroupItem>
            <ToggleGroupItem value="validations">{t('notifications.validations', { count: pendingValidations })}</ToggleGroupItem>
          </ToggleGroup>
        </div>
        <ul className="max-h-[420px] overflow-y-auto border-t">
          {shown.length === 0 && <li className="px-4 py-6 text-center text-muted-foreground">{t('notifications.empty')}</li>}
          {shown.map((entry) => (
            <Row
              key={entry.id}
              entry={entry}
              now={now}
              onOpen={() => {
                leaving.current = FOCUSING_VIEWS.has(entry.view ?? '')
                setOpen(false)
                onOpen(entry)
              }}
            />
          ))}
        </ul>
        <div className="border-t px-4 py-2.5 text-[12px] text-muted-foreground">
          {t('notifications.footer')} ·{' '}
          <button
            type="button"
            className="cursor-pointer text-primary hover:underline"
            onClick={() => {
              setOpen(false)
              onOpenSettings()
            }}
          >
            {t('notifications.settings')}
          </button>
        </div>
      </PopoverContent>
    </Popover>
  )
}
