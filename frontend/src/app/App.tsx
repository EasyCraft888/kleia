import { CircleDollarSign, LifeBuoy, Settings } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { HelpPanel } from '@/features/help'
import { useLanguagePreference } from '@/features/settings'
import { useTranslation } from '@/shared/i18n'
import { useSystemTheme } from '@/shared/ui/theme'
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

  const open = (next: SidebarView) => {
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
            <HelpPanel />
          </SidePanel>
        )
        break
      case 'module':
        panel = (
          <SidePanel icon={MODULE_ICONS[view.id]} title={t(`shell.module.${view.id}`)} onClose={close}>
            <Empty />
          </SidePanel>
        )
        break
      case 'costs':
        panel = (
          <SidePanel icon={<CircleDollarSign aria-hidden />} title={t('shell.costs')} onClose={close}>
            <Empty />
          </SidePanel>
        )
        break
      case 'settings':
        panel = (
          <SidePanel icon={<Settings aria-hidden />} title={t('shell.settings')} onClose={close}>
            <Empty />
          </SidePanel>
        )
        break
    }
  }

  return (
    <TooltipProvider>
      <Shell
        sidebar={
          <Sidebar
            pendingValidations={0}
            active={view}
            onNewConversation={() => undefined}
            onOpenNotifications={() => undefined}
            onOpen={open}
          />
        }
        header={<h1 className="truncate text-[16px] font-semibold tracking-[-0.01em]">{t('shell.newConversation')}</h1>}
        panel={panel}
        onOpenPanel={() => {
          setView(lastView)
        }}
      >
        <div className="flex h-full items-center justify-center p-7 text-muted-foreground">
          {t('shell.emptyConversation')}
        </div>
      </Shell>
    </TooltipProvider>
  )
}
