import { useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import {
  changeLanguage,
  resolveLanguage,
  systemLanguages,
  useTranslation,
  type LanguagePreference,
} from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { saveLanguagePreference } from '../api/language'
import { saveModuleConfig, saveSettings } from '../api/settings'
import { useSettings } from '../model/useSettings'
import { BudgetSection } from './BudgetSection'
import { FoldersSection } from './FoldersSection'
import { GeneralSection } from './GeneralSection'
import { IncognitoSection } from './IncognitoSection'
import { KnowledgeSection } from './KnowledgeSection'
import { McpSection } from './McpSection'
import { ModulePage } from './ModulePage'
import { NotificationsSection } from './NotificationsSection'
import { PermissionsSection } from './PermissionsSection'
import { PluginsSection } from './PluginsSection'
import { ProvidersSection } from './ProvidersSection'

export const SECTIONS = [
  'general',
  'providers',
  'permissions',
  'folders',
  'knowledge',
  'notifications',
  'incognito',
  'lock',
  'budget',
  'plugins',
  'mcp',
  'skills',
  'modules',
] as const
export type Section = (typeof SECTIONS)[number]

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
  /** The Lock section (composed by the app, from features/lock). */
  renderLock?: () => ReactNode
}

/** Settings screen: secondary navigation and the current section. */
export function SettingsView({
  initialSection = 'general',
  initialModule,
  renderModuleExtra,
  renderSkills,
  renderLock,
}: SettingsViewProps) {
  const { t, i18n } = useTranslation()
  const [section, setSection] = useState<Section>(initialSection)
  const [moduleId, setModuleId] = useState<string | undefined>(initialModule)
  const { settings, models, modules, failure, run, reload } = useSettings()
  const current = modules.find((m) => m.id === moduleId) ?? modules[0]
  const moduleName = (id: string) => {
    const key = `modules.${id}.name`
    return i18n.exists(key) ? (t as unknown as (k: string) => string)(key) : id
  }

  const onLanguage = (language: LanguagePreference) => {
    void run(async () => {
      await saveLanguagePreference(language)
      await changeLanguage(resolveLanguage(language, systemLanguages()))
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
          />
        )
        break
      case 'providers':
        content = (
          <ProvidersSection
            providers={settings.providers ?? []}
            models={models}
            defaultModel={settings.defaultModel}
            onDefaultModel={(name) => void run(() => saveSettings.defaultModel(name))}
            onSaveKey={(id, key) => run(() => saveSettings.providerKey(id, key))}
            onSaveModels={(id, list) => run(() => saveSettings.providerModels(id, list))}
            onSaveAddress={(id, url) => run(() => saveSettings.providerURL(id, url))}
          />
        )
        break
      case 'permissions':
        content = (
          <PermissionsSection
            rules={settings.permissions ?? []}
            onSave={(rules) => run(() => saveSettings.permissions(rules))}
          />
        )
        break
      case 'folders':
        content = (
          <FoldersSection folders={settings.allowedFolders ?? []} onSave={(f) => run(() => saveSettings.folders(f))} />
        )
        break
      case 'knowledge':
        content = <KnowledgeSection />
        break
      case 'notifications':
        content = (
          <NotificationsSection
            notifications={settings.notifications}
            onSave={(n) => run(() => saveSettings.notifications(n))}
          />
        )
        break
      case 'incognito':
        content = (
          <IncognitoSection incognito={settings.incognito} onSave={(v) => run(() => saveSettings.incognito(v))} />
        )
        break
      case 'lock':
        content = renderLock?.() ?? null
        break
      case 'budget':
        content = <BudgetSection budget={settings.budget} onSave={(b) => run(() => saveSettings.budget(b))} />
        break
      case 'plugins':
        content = <PluginsSection />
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
            >
              {renderModuleExtra?.(current.id)}
            </ModulePage>
          )
        break
    }
  }

  const link = (s: Section) => (
    <li key={s}>
      <button
        type="button"
        aria-current={s === section ? 'page' : undefined}
        className={cn(
          'flex h-[30px] w-full cursor-pointer items-center rounded-sm px-2 text-left hover:bg-accent',
          s === section && 'bg-selected font-semibold hover:bg-selected',
        )}
        onClick={() => {
          setSection(s)
        }}
      >
        {t(`settings.section.${s}`)}
      </button>
    </li>
  )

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
            : modules.map((m) => (
                <li key={m.id}>
                  <button
                    type="button"
                    aria-current={section === 'modules' && current?.id === m.id ? 'page' : undefined}
                    className={cn(
                      'flex h-[30px] w-full cursor-pointer items-center rounded-sm px-2 text-left hover:bg-accent',
                      section === 'modules' && current?.id === m.id && 'bg-selected font-semibold hover:bg-selected',
                    )}
                    onClick={() => {
                      setSection('modules')
                      setModuleId(m.id)
                    }}
                  >
                    {moduleName(m.id)}
                  </button>
                </li>
              ))}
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
