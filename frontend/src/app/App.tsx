import { CircleDollarSign, LifeBuoy } from 'lucide-react'
import { useCallback, useState, type ReactNode } from 'react'
import {
  ConversationList,
  ConversationSearch,
  createConversation,
  renameConversation,
  setPinned,
  useConversations,
} from '@/features/conversations'
import { ChatView } from '@/features/chat'
import { CostsPanel, useMonthCost } from '@/features/costs'
import { InboxPanel } from '@/features/email'
import { HelpPanel, parseHelpTarget } from '@/features/help'
import { ModelHeader } from '@/features/models'
import { Notifications, type NotificationEntry } from '@/features/notifications'
import { SettingsView, useLanguagePreference } from '@/features/settings'
import { Validations } from '@/features/validation'
import { useTranslation } from '@/shared/i18n'
import { useSystemTheme } from '@/shared/ui/theme'
import { Toaster } from '@/shared/ui/sonner'
import { TooltipProvider } from '@/shared/ui/tooltip'
import { Shell } from './shell/Shell'
import { SidePanel } from './shell/SidePanel'
import { MODULE_ICONS, Sidebar, type SidebarView } from './shell/Sidebar'

function Empty() {
  const { t } = useTranslation()
  return <p className="p-4 text-muted-foreground">{t('shell.emptyPanel')}</p>
}

export function App() {
  useLanguagePreference()
  useSystemTheme()
  const { t } = useTranslation()
  const [view, setView] = useState<SidebarView | undefined>({ kind: 'help' })
  const [lastView, setLastView] = useState<SidebarView>({ kind: 'help' })
  const { conversations } = useConversations()
  const monthCost = useMonthCost()
  const [activeId, setActive] = useState<string | undefined>(undefined)
  // The central area shows the chat, or the settings.
  const [screen, setScreen] = useState<'chat' | 'settings'>('chat')
  // The module page the settings open on, when a panel points to it.
  const [settingsModule, setSettingsModule] = useState<string | undefined>(undefined)
  const setActiveId = useCallback((id: string | undefined) => {
    setActive(id)
    setScreen('chat')
  }, [])
  const active = conversations.find((c) => c.id === activeId)
  const report = (error: unknown) => {
    console.error('conversations:', error)
  }

  const openNotification = useCallback(
    (entry: NotificationEntry) => {
      if (entry.conversation !== undefined && entry.conversation !== '') {
        setActiveId(entry.conversation)
      } else if (entry.view === 'settings') {
        setScreen('settings')
      } else if (entry.view === 'costs') {
        const view: SidebarView = { kind: 'costs' }
        setView(view)
        setLastView(view)
      }
    },
    [setActiveId],
  )

  const createConversationId = useCallback(() => createConversation().then((c) => c.id), [])
  // Choosing a model before the first message creates and opens the conversation.
  const createConversationWithId = useCallback(
    () =>
      createConversation().then((c) => {
        setActiveId(c.id)
        return c.id
      }),
    [setActiveId],
  )

  const newConversation = () => {
    createConversation()
      .then((c) => {
        setActiveId(c.id)
      })
      .catch(report)
  }

  const open = (next: SidebarView) => {
    if (next.kind === 'settings') {
      setSettingsModule(undefined)
      setScreen('settings')
      return
    }
    setView(next)
    setLastView(next)
  }

  let panel: ReactNode
  if (view !== undefined) {
    const close = () => {
      setView(undefined)
    }
    switch (view.kind) {
      case 'help':
        panel = (
          <SidePanel icon={<LifeBuoy aria-hidden />} title={t('shell.help')} onClose={close}>
            <HelpPanel
              key={view.target}
              {...(view.target === undefined ? {} : { initialTarget: parseHelpTarget(view.target) })}
            />
          </SidePanel>
        )
        break
      case 'module':
        panel = (
          <SidePanel icon={MODULE_ICONS[view.id]} title={t(`shell.module.${view.id}`)} onClose={close}>
            {view.id === 'emails' ? (
              <InboxPanel
                onOpenSettings={() => {
                  setSettingsModule('email')
                  setScreen('settings')
                }}
              />
            ) : (
              <Empty />
            )}
          </SidePanel>
        )
        break
      case 'costs':
        panel = (
          <SidePanel icon={<CircleDollarSign aria-hidden />} title={t('shell.costs')} onClose={close}>
            <CostsPanel />
          </SidePanel>
        )
        break
      case 'settings':
        break
    }
  }

  return (
    <TooltipProvider>
      <Shell
        sidebar={
          <Sidebar
            pendingValidations={0}
            {...(monthCost === undefined ? {} : { monthCost })}
            active={screen === 'settings' ? { kind: 'settings' } : view}
            onNewConversation={newConversation}
            search={<ConversationSearch onOpen={setActiveId} />}
            bell={
              <Notifications
                onOpen={openNotification}
                onOpenSettings={() => {
                  open({ kind: 'settings' })
                }}
              />
            }
            conversations={
              <ConversationList
                conversations={conversations}
                activeId={activeId}
                onOpen={setActiveId}
                onPin={(id, pinned) => {
                  setPinned(id, pinned).catch(report)
                }}
                onRename={(id, title) => {
                  renameConversation(id, title).catch(report)
                }}
              />
            }
            onOpenNotifications={() => undefined}
            onOpen={open}
          />
        }
        header={
          screen === 'settings' ? (
            <h1 className="truncate text-[16px] font-semibold tracking-[-0.01em]">{t('settings.title')}</h1>
          ) : (
            <>
              <h1 className="truncate text-[16px] font-semibold tracking-[-0.01em]">
                {active === undefined || active.title === '' ? t('conversations.untitled') : active.title}
              </h1>
              <ModelHeader conversationId={activeId} createConversation={createConversationWithId} />
            </>
          )
        }
        panel={panel}
        onOpenPanel={() => {
          setView(lastView)
        }}
      >
        {screen === 'settings' ? (
          <SettingsView
            key={settingsModule ?? ''}
            {...(settingsModule === undefined ? {} : { initialSection: 'modules', initialModule: settingsModule })}
          />
        ) : (
          <ChatView
            conversationId={activeId}
            createConversation={createConversationId}
            onConversationCreated={setActiveId}
            onShowSources={() => {
              open({ kind: 'help', target: 'contenu-externe' })
            }}
          />
        )}
      </Shell>
      <Validations />
      <Toaster />
    </TooltipProvider>
  )
}
