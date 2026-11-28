import {
  Bell,
  BookUser,
  CalendarDays,
  CircleDollarSign,
  FileText,
  Folder,
  Globe,
  LifeBuoy,
  Mail,
  Plus,
  Puzzle,
  Search,
  Settings,
  SquareCheck,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { ScrollArea } from '@/shared/ui/scroll-area'
import { Separator } from '@/shared/ui/separator'
import { NavItem, SectionLabel } from './NavItem'

export const MODULES = ['tasks', 'notes', 'emails', 'calendar', 'contacts', 'files', 'web'] as const
export type ModuleId = (typeof MODULES)[number]

export const MODULE_ICONS: Record<ModuleId, ReactNode> = {
  tasks: <SquareCheck aria-hidden />,
  notes: <FileText aria-hidden />,
  emails: <Mail aria-hidden />,
  calendar: <CalendarDays aria-hidden />,
  contacts: <BookUser aria-hidden />,
  files: <Folder aria-hidden />,
  web: <Globe aria-hidden />,
}

export interface PluginEntry {
  id: string
  name: string
  unreviewed: boolean
}

/** A view of the right panel or of the central area opened from the sidebar. */
export type SidebarView =
  { kind: 'module'; id: ModuleId } | { kind: 'costs' } | { kind: 'settings' } | { kind: 'help'; target?: string }

export interface SidebarProps {
  pendingValidations: number
  moduleCounts?: Partial<Record<ModuleId, number>>
  plugins?: readonly PluginEntry[]
  /** Month amount shown next to "Costs", already formatted. */
  monthCost?: string
  active?: SidebarView | undefined
  /** Projects area, above the conversations (E30-9). */
  projects?: ReactNode
  /** Conversations area (E7-2). */
  conversations?: ReactNode
  /** Search field (E7-2). */
  search?: ReactNode
  /** Notification bell and centre (E7-8); a plain bell otherwise. */
  bell?: ReactNode
  onNewConversation: () => void
  onOpenNotifications: () => void
  onOpen: (view: SidebarView) => void
}

function isActive(active: SidebarView | undefined, view: SidebarView): boolean {
  if (active?.kind !== view.kind) {
    return false
  }
  return active.kind !== 'module' || (view.kind === 'module' && active.id === view.id)
}

/** 248px sidebar on the surface background (Sidebar v2). */
export function Sidebar({
  pendingValidations,
  moduleCounts = {},
  plugins = [],
  monthCost,
  active,
  projects,
  conversations,
  search,
  bell,
  onNewConversation,
  onOpenNotifications,
  onOpen,
}: SidebarProps) {
  const { t } = useTranslation()
  const bellLabel =
    pendingValidations > 0 ? t('shell.notificationsPending', { count: pendingValidations }) : t('shell.notifications')

  return (
    <nav
      aria-label={t('shell.sidebar')}
      className="flex h-full w-[248px] flex-none flex-col border-r bg-card text-[13px]"
    >
      <div className="flex h-[52px] flex-none items-center gap-0.5 border-b pr-2 pl-4">
        <div className="mr-auto text-[17px] font-semibold tracking-[-0.02em]">{t('shell.desk')}</div>
        {bell ?? (
          <Button variant="ghost" size="icon" aria-label={bellLabel} className="relative" onClick={onOpenNotifications}>
            <Bell aria-hidden className="size-4" />
            {pendingValidations > 0 && (
              <Badge variant="count" aria-hidden className="absolute top-0.5 right-px">
                {pendingValidations}
              </Badge>
            )}
          </Button>
        )}
        <Button variant="ghost" size="icon" aria-label={t('shell.newConversation')} onClick={onNewConversation}>
          <Plus aria-hidden className="size-4" />
        </Button>
      </div>
      <div className="px-3 pt-3 pb-1.5">
        {search ?? (
          <div className="flex h-8 items-center gap-2 rounded-md border bg-background px-2.5 text-muted-foreground">
            <Search aria-hidden className="size-4" />
            <span>{t('shell.search')}</span>
            <span className="ml-auto font-mono text-[11px]">{t('shell.searchShortcut')}</span>
          </div>
        )}
      </div>
      <ScrollArea className="min-h-0 flex-1">
        <div className="flex flex-col gap-px px-2 py-1">
          {projects}
          {conversations}
          <Separator className="mt-2.5 mb-0.5" />
          <SectionLabel id="sidebar-modules">{t('shell.modules')}</SectionLabel>
          <ul aria-labelledby="sidebar-modules" className="flex flex-col gap-px">
            {MODULES.map((id) => {
              const view: SidebarView = { kind: 'module', id }
              const count = moduleCounts[id]
              return (
                <li key={id}>
                  <NavItem
                    icon={MODULE_ICONS[id]}
                    label={t(`shell.module.${id}`)}
                    active={isActive(active, view)}
                    trailing={
                      count === undefined || count === 0 ? undefined : (
                        <span className="text-[11px] text-muted-foreground">{count}</span>
                      )
                    }
                    onClick={() => {
                      onOpen(view)
                    }}
                  />
                </li>
              )
            })}
          </ul>
          {plugins.length > 0 && (
            <>
              <SectionLabel id="sidebar-plugins">{t('shell.plugins')}</SectionLabel>
              <ul aria-labelledby="sidebar-plugins" className="flex flex-col gap-px">
                {plugins.map((plugin) => (
                  <li key={plugin.id}>
                    <NavItem
                      icon={<Puzzle aria-hidden />}
                      label={plugin.name}
                      trailing={
                        plugin.unreviewed ? (
                          <Badge variant="outline" className="px-[5px] text-[10px]">
                            {t('shell.unreviewed')}
                          </Badge>
                        ) : undefined
                      }
                    />
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      </ScrollArea>
      <div className="flex flex-none flex-col gap-px border-t px-2 py-1.5">
        <NavItem
          icon={<CircleDollarSign aria-hidden />}
          label={t('shell.costs')}
          active={isActive(active, { kind: 'costs' })}
          trailing={
            monthCost === undefined ? undefined : <span className="text-[11px] text-muted-foreground">{monthCost}</span>
          }
          onClick={() => {
            onOpen({ kind: 'costs' })
          }}
        />
        <NavItem
          icon={<Settings aria-hidden />}
          label={t('shell.settings')}
          active={isActive(active, { kind: 'settings' })}
          onClick={() => {
            onOpen({ kind: 'settings' })
          }}
        />
        <NavItem
          icon={<LifeBuoy aria-hidden />}
          label={t('shell.help')}
          active={isActive(active, { kind: 'help' })}
          onClick={() => {
            onOpen({ kind: 'help' })
          }}
        />
      </div>
    </nav>
  )
}
