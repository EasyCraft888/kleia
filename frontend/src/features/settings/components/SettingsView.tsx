import {
  AudioLines,
  Bell,
  Blocks,
  BookUser,
  Bot,
  Boxes,
  CalendarDays,
  Brain,
  CircleDollarSign,
  EyeOff,
  FileText,
  FolderLock,
  Globe,
  Mail,
  Puzzle,
  Search,
  Server,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Users,
  Wand2,
  Zap,
  type LucideIcon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { resolveLanguage, systemLanguages, useTranslation, type LanguagePreference } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { saveLanguagePreference, showLanguage } from '../api/language'
import { pickFolder, pickPresentationTemplate, saveModuleConfig, saveSettings } from '../api/settings'
import { useSettings } from '../model/useSettings'
import { BudgetSection } from './BudgetSection'
import { ContaminationSection } from './ContaminationSection'
import { DocumentsSection } from './DocumentsSection'
import { FoldersSection } from './FoldersSection'
import { GeneralSection } from './GeneralSection'
import { IncognitoSection } from './IncognitoSection'
import { KnowledgeSection } from './KnowledgeSection'
import { LightModelSection } from './LightModelSection'
import { McpSection } from './McpSection'
import { ModulePage } from './ModulePage'
import { NotificationsSection } from './NotificationsSection'
import { PermissionsSection } from './PermissionsSection'
import { ProvidersSection, providersSectionProps } from './ProvidersSection'
import { SubAgentsSection } from './SubAgentsSection'
import { ToolkitSection } from './ToolkitSection'
import { TranscriptionSection } from './TranscriptionSection'

export const SECTIONS = [
  'general',
  'providers',
  'permissions',
  'contamination',
  'folders',
  'knowledge',
  'transcription',
  'documents',
  'toolkit',
  'lightmodel',
  'notifications',
  'incognito',
  'budget',
  'subagents',
  'mcp',
  'skills',
  'modules',
] as const
export type Section = (typeof SECTIONS)[number]

/** Tells whether a name is a section of the settings (a link from outside). */
export function isSettingsSection(name: string): name is Section {
  return (SECTIONS as readonly string[]).includes(name)
}

const SECTION_ICONS: Record<Section, LucideIcon> = {
  general: SlidersHorizontal,
  providers: Bot,
  permissions: ShieldCheck,
  contamination: ShieldAlert,
  folders: FolderLock,
  knowledge: Sparkles,
  transcription: AudioLines,
  documents: FileText,
  toolkit: Boxes,
  lightmodel: Zap,
  notifications: Bell,
  incognito: EyeOff,
  budget: CircleDollarSign,
  subagents: Users,
  mcp: Server,
  skills: Wand2,
  modules: Blocks,
}

/** Icon of a module page, by module id; unknown ids get the puzzle. */
const MODULE_ICONS: Partial<Record<string, LucideIcon>> = {
  websearch: Globe,
  email: Mail,
  calendar: CalendarDays,
  contacts: BookUser,
  memory: Brain,
  knowledge: Search,
}

/** Same row style as the main sidebar's NavItem (app/shell, not importable here). */
const rowClass = (active: boolean) =>
  cn(
    'flex h-[30px] w-full cursor-pointer items-center gap-2.5 rounded-sm px-2 text-left hover:bg-accent [&_svg]:size-4 [&_svg]:shrink-0',
    active && 'bg-selected font-semibold hover:bg-selected',
  )

export interface SettingsViewProps {
  initialSection?: Section
  /** The module page shown first in the modules section. */
  initialModule?: string
  /**
   * What a module adds below its generated form (composed by the app: the
   * settings import no other feature); nothing by default.
   */
  renderModuleExtra?: (moduleId: string) => ReactNode
  /** The Skills section (composed by the app, from features/skills). */
  renderSkills?: () => ReactNode
  /** Reopens the setup wizard (E38-15); no button without it. */
  onOpenSetup?: () => void
  /** Opens a page of the user guide ("page#section"); no guide link without it. */
  onOpenGuide?: (target: string) => void
}

/** Settings screen: secondary navigation and the current section. */
export function SettingsView({
  initialSection = 'general',
  initialModule,
  renderModuleExtra,
  renderSkills,
  onOpenSetup,
  onOpenGuide,
}: SettingsViewProps) {
  const { t, i18n } = useTranslation()
  const [section, setSection] = useState<Section>(initialSection)
  const [moduleId, setModuleId] = useState<string | undefined>(initialModule)
  // The account a "Reconnect" opens in its module's page, until another page is shown.
  const [editAccount, setEditAccount] = useState<string | undefined>(undefined)
  const { settings, models, modules, failure, run, check, reload } = useSettings()
  const current = modules.find((m) => m.id === moduleId) ?? modules[0]
  const moduleName = (id: string) => {
    const key = `modules.${id}.name`
    return i18n.exists(key) ? (t as unknown as (k: string) => string)(key) : id
  }

  const onLanguage = (language: LanguagePreference) => {
    void run(async () => {
      await saveLanguagePreference(language)
      await showLanguage(resolveLanguage(language, systemLanguages()))
    })
  }

  let content: ReactNode = null
  if (settings !== undefined) {
    switch (section) {
      case 'general':
        content = (
          <GeneralSection
            language={settings.language === 'en' || settings.language === 'fr' ? settings.language : ''}
            onLanguage={onLanguage}
            explainCommands={settings.explainCommands}
            onExplainCommands={(on) => {
              void run(() => saveSettings.explainCommands(on))
            }}
            {...(onOpenSetup === undefined ? {} : { onOpenSetup })}
          />
        )
        break
      case 'providers':
        content = <ProvidersSection {...providersSectionProps(settings, models, run, check)} />
        break
      case 'permissions':
        content = (
          <PermissionsSection
            rules={settings.permissions ?? []}
            onSave={(rules) => run(() => saveSettings.permissions(rules))}
            accounts={(modules.find((m) => m.id === 'email')?.accounts ?? []).map((a) => a.id)}
            pickFolder={pickFolder}
            onError={(error) => {
              // Shown like a failed save.
              void run(() => {
                throw error
              })
            }}
            grants={settings.contaminatedGrants ?? []}
            tools={settings.tools ?? []}
            onSaveGrants={(grants) => run(() => saveSettings.contaminatedGrants(grants))}
          />
        )
        break
      case 'folders':
        content = (
          <FoldersSection
            folders={settings.allowedFolders ?? []}
            onSave={(f) => run(() => saveSettings.folders(f))}
            artifactsFolder={settings.artifactsFolder}
            onSaveArtifactsFolder={(folder) => run(() => saveSettings.artifactsFolder(folder))}
            pickFolder={pickFolder}
            presentationTemplate={{
              template: settings.presentationTemplate,
              error: settings.presentationTemplateError,
              onSave: (path) => run(() => saveSettings.presentationTemplate(path)),
              pickTemplate: pickPresentationTemplate,
            }}
          />
        )
        break
      case 'knowledge':
        content = (
          <KnowledgeSection
            onReconnect={(account) => {
              setSection('modules')
              setModuleId('email')
              setEditAccount(account)
            }}
            onOpenToolkit={() => {
              setSection('toolkit')
            }}
          />
        )
        break
      case 'transcription':
        content = <TranscriptionSection />
        break
      case 'documents':
        content = <DocumentsSection />
        break
      case 'toolkit':
        content = <ToolkitSection {...(onOpenGuide === undefined ? {} : { onOpenGuide })} />
        break
      case 'lightmodel':
        content = <LightModelSection />
        break
      case 'notifications':
        content = (
          <NotificationsSection
            notifications={settings.notifications}
            onSave={(n) => run(() => saveSettings.notifications(n))}
          />
        )
        break
      case 'contamination':
        content = (
          <ContaminationSection
            contamination={settings.contamination}
            onSave={(v) => run(() => saveSettings.contamination(v))}
          />
        )
        break
      case 'incognito':
        content = (
          <IncognitoSection incognito={settings.incognito} onSave={(v) => run(() => saveSettings.incognito(v))} />
        )
        break
      case 'budget':
        content = <BudgetSection budget={settings.budget} onSave={(b) => run(() => saveSettings.budget(b))} />
        break
      case 'subagents':
        content = (
          <SubAgentsSection
            subAgents={settings.subAgents}
            onSave={(v) => run(() => saveSettings.subAgents(v))}
            onToggleAgent={(name, enabled) => run(() => saveSettings.subAgentEnabled(name, enabled))}
            models={models.map((m) => `${m.provider}/${m.model}`)}
            onSaveAgent={async (name, profile) => {
              try {
                await (name === undefined ? saveSettings.createAgent(profile) : saveSettings.updateAgent(name, profile))
                reload()
                return undefined
              } catch (error: unknown) {
                return error
              }
            }}
            onDeleteAgent={(name) => run(() => saveSettings.deleteAgent(name))}
            onDraftAgent={(description) => saveSettings.draftAgent(description)}
          />
        )
        break
      case 'mcp':
        content = <McpSection />
        break
      case 'skills':
        content = renderSkills?.() ?? null
        break
      case 'modules':
        content =
          current === undefined ? (
            <p className="text-muted-foreground">{t('settings.modules.empty')}</p>
          ) : (
            <ModulePage
              key={current.id}
              module={current}
              onSave={async (config, enabled) => {
                try {
                  await saveModuleConfig(current.id, config, enabled)
                  reload()
                  return undefined
                } catch (error: unknown) {
                  return error
                }
              }}
              onAccountsChanged={reload}
              {...(editAccount === undefined ? {} : { editAccount })}
            >
              {renderModuleExtra?.(current.id)}
            </ModulePage>
          )
        break
    }
  }

  const link = (s: Section) => {
    const Icon = SECTION_ICONS[s]
    return (
      <li key={s}>
        <button
          type="button"
          aria-current={s === section ? 'page' : undefined}
          className={rowClass(s === section)}
          onClick={() => {
            setSection(s)
            setEditAccount(undefined)
          }}
        >
          <Icon aria-hidden />
          <span className="min-w-0 flex-1 truncate">{t(`settings.section.${s}`)}</span>
        </button>
      </li>
    )
  }

  return (
    <div className="flex h-full min-h-0">
      <nav aria-label={t('settings.navigation')} className="w-52 flex-none border-r p-2">
        <ul className="flex flex-col gap-px">{SECTIONS.filter((s) => s !== 'modules').map(link)}</ul>
        <div className="px-2 pt-3 pb-1 text-[12px] font-medium text-muted-foreground">
          {t('settings.section.modules')}
        </div>
        <ul className="flex flex-col gap-px">
          {modules.length === 0
            ? link('modules')
            : modules.map((m) => {
                const Icon = MODULE_ICONS[m.id] ?? Puzzle
                const active = section === 'modules' && current?.id === m.id
                return (
                  <li key={m.id}>
                    <button
                      type="button"
                      aria-current={active ? 'page' : undefined}
                      className={rowClass(active)}
                      onClick={() => {
                        setSection('modules')
                        setModuleId(m.id)
                        setEditAccount(undefined)
                      }}
                    >
                      <Icon aria-hidden />
                      <span className="min-w-0 flex-1 truncate">{moduleName(m.id)}</span>
                    </button>
                  </li>
                )
              })}
        </ul>
      </nav>
      <section aria-labelledby="settings-section-title" className="min-w-0 flex-1 overflow-y-auto px-7 py-6">
        <div className="flex max-w-3xl flex-col gap-4">
          <h2 id="settings-section-title" className="text-[21px] font-semibold">
            {section === 'modules' && current !== undefined ? moduleName(current.id) : t(`settings.section.${section}`)}
          </h2>
          {settings?.safeMode === true && (
            <p role="alert" className="rounded-md bg-brand-100 px-3 py-2 text-brand-800">
              {t('settings.safeMode')}
            </p>
          )}
          {failure !== undefined && (
            <p className="text-primary">
              <ErrorMessage error={failure} />
            </p>
          )}
          {content}
        </div>
      </section>
    </div>
  )
}
