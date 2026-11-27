import { useState, type ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs'
import { loadLastTab, saveLastTab, TABS, type Tab } from '../model/tabs'
import { FilesTab } from './FilesTab'
import { PermissionsTab } from './PermissionsTab'
import { SettingsTab } from './SettingsTab'
import { SourcesTab } from './SourcesTab'

export interface ConversationPanelProps {
  /** The active conversation; none shows an empty state. */
  conversationId: string | undefined
  /** Opens a file in the side panel's preview. */
  onOpenFile: (path: string) => void
  /** The model picker of the Settings tab, composed by the shell. */
  modelPicker?: ReactNode
  /** The project of the conversation and "Move to…", composed by the shell (E30-9). */
  projectField?: ReactNode
}

/**
 * The conversation panel of the side panel (E26-4): its files, its search
 * scope, its permissions and its settings, in tabs; the last tab used is
 * remembered. It follows the active conversation.
 */
export function ConversationPanel({ conversationId, onOpenFile, modelPicker, projectField }: ConversationPanelProps) {
  const { t } = useTranslation()
  const [tab, setTab] = useState<Tab>(loadLastTab)
  if (conversationId === undefined) {
    return <p className="p-4 text-muted-foreground">{t('conversationPanel.noConversation')}</p>
  }
  return (
    <Tabs
      className="p-4"
      value={tab}
      onValueChange={(next) => {
        const saved = saveLastTab(next)
        if (saved !== undefined) {
          setTab(saved)
        }
      }}
    >
      <TabsList className="w-full">
        {TABS.map((name) => (
          <TabsTrigger key={name} value={name}>
            {t(`conversationPanel.tabs.${name}`)}
          </TabsTrigger>
        ))}
      </TabsList>
      <TabsContent value="files" className="pt-2">
        <FilesTab key={conversationId} conversationId={conversationId} onOpenFile={onOpenFile} />
      </TabsContent>
      <TabsContent value="sources" className="pt-2">
        <SourcesTab key={conversationId} conversationId={conversationId} />
      </TabsContent>
      <TabsContent value="permissions" className="pt-2">
        <PermissionsTab key={conversationId} conversationId={conversationId} />
      </TabsContent>
      <TabsContent value="settings" className="pt-2">
        <SettingsTab
          key={conversationId}
          conversationId={conversationId}
          {...(modelPicker === undefined ? {} : { modelPicker })}
          {...(projectField === undefined ? {} : { projectField })}
        />
      </TabsContent>
    </Tabs>
  )
}
