import { CircleDollarSign, FileText, LifeBuoy, SlidersHorizontal } from 'lucide-react'
import { useCallback, useMemo, useState, type ReactNode } from 'react'
import {
  ConversationList,
  ConversationSearch,
  createConversation,
  deleteConversation,
  renameConversation,
  setPinned,
  useConversations,
} from '@/features/conversations'
import { ChatView, DetailsToggle, useShowDetails, type ToolCall } from '@/features/chat'
import { ConversationPanel } from '@/features/conversation-panel'
import { CostsPanel, useMonthCost } from '@/features/costs'
import { FilePreviewPanel, fileName, fileResultViews } from '@/features/files'
import { HelpPanel, parseHelpTarget } from '@/features/help'
import {
  IncognitoAnnouncer,
  IncognitoControl,
  IncognitoIndicator,
  useFollowCurrentConversation,
} from '@/features/incognito'
import { ModelHeader, ModelPicker } from '@/features/models'
import { NotesPanel, noteResultViews, scratchpadResultViews, type LeaveGuard, type NoteRequest } from '@/features/notes'
import { ConversationProject, ProjectHeader, ProjectPage, ProjectsNav, useProjects } from '@/features/projects'
import { Notifications, type NotificationEntry } from '@/features/notifications'
import {
  isSettingsSection,
  SettingsView,
  SetupWizard,
  useLanguagePreference,
  useSetupAtStartup,
  type Section,
} from '@/features/settings'
import { ErrorLinksProvider, type ErrorLinks } from '@/shared/errors'
import { SkillsSection, skillResultViews, useEnabledSkills } from '@/features/skills'
import { TasksPanel, taskResultViews } from '@/features/tasks'
import { Validations } from '@/features/validation'
import { useTranslation } from '@/shared/i18n'
import { useSystemTheme } from '@/shared/ui/theme'
import { Toaster } from '@/shared/ui/sonner'
import { Button } from '@/shared/ui/button'
import { TooltipProvider } from '@/shared/ui/tooltip'
import { Shell } from './shell/Shell'
import { SidePanel } from './shell/SidePanel'
import { MODULE_ICONS, Sidebar, type SidebarView } from './shell/Sidebar'
import { renderModuleExtra } from './moduleExtras'
import { MODULE_PANELS } from './modulePanels'
import { renderToolResult } from './toolResults'
import { logger } from '@/shared/logging'

/**
 * A view of the right panel: one opened from the sidebar, a file preview,
 * or the panel of the active conversation (E26-4).
 */
type PanelView = SidebarView | { kind: 'file'; path: string } | { kind: 'conversation' }

function Empty() {
  const { t } = useTranslation()
  return <p className="p-4 text-muted-foreground">{t('shell.emptyPanel')}</p>
}

export function App() {
  useLanguagePreference()
  useSystemTheme()
  const { t } = useTranslation()
  const [view, setView] = useState<PanelView | undefined>({ kind: 'help' })
  const [lastView, setLastView] = useState<PanelView>({ kind: 'help' })
  const { conversations } = useConversations()
  const { projects, loaded: projectsLoaded } = useProjects()
  const monthCost = useMonthCost()
  // The enabled skills, offered by "/" in the composer (E18-8).
  const enabledSkills = useEnabledSkills()
  const [activeId, setActive] = useState<string | undefined>(undefined)
  // The central area shows the chat, the settings, the setup wizard, or
  // the page of a project (E30-9).
  const [screen, setScreen] = useState<'chat' | 'settings' | 'setup' | 'project'>('chat')
  const [projectId, setProjectId] = useState<string | undefined>(undefined)
  const [showDetails, setShowDetails] = useShowDetails()
  const openProject = useCallback((id: string) => {
    setProjectId(id)
    setScreen('project')
  }, [])
  // The setup wizard opens at startup when the setup lacks something and
  // the user never went through it (E38-15).
  const openSetup = useCallback(() => {
    setScreen('setup')
  }, [])
  useSetupAtStartup(openSetup)
  // The module page the settings open on, when a panel points to it.
  const [settingsModule, setSettingsModule] = useState<string | undefined>(undefined)
  // The section the settings open on, when an error message points to it.
  const [settingsSection, setSettingsSection] = useState<Section | undefined>(undefined)
  const setActiveId = useCallback((id: string | undefined) => {
    setActive(id)
    setScreen('chat')
  }, [])
  // Turning incognito on or off opens a new conversation: show it (E15-6).
  useFollowCurrentConversation(setActiveId)
  const active = conversations.find((c) => c.id === activeId)
  // A conversation of a known project is listed under it, not in "Recent";
  // until the projects are known, no conversation of a project is listed.
  const projectIds = new Set(projects.map((p) => p.id))
  const inRecent = (c: { project: string }) => (projectsLoaded ? !projectIds.has(c.project) : c.project === '')
  const listActions = {
    activeId,
    onOpen: setActiveId,
    onPin: (id: string, pinned: boolean) => {
      setPinned(id, pinned).catch(report)
    },
    onRename: (id: string, title: string) => {
      renameConversation(id, title).catch(report)
    },
    onDelete: (id: string) => {
      deleteConversation(id)
        .then(() => {
          // The chat leaves the deleted conversation for an empty one,
          // created at the first message.
          setActive((current) => (current === id ? undefined : current))
        })
        .catch(report)
    },
  }
  // The notes panel guards its unsaved changes: the panel is closed or
  // replaced only once the user agreed (E8-7).
  const [notesGuard, setGuard] = useState<LeaveGuard | undefined>(undefined)
  const setNotesGuard = useCallback((guard: LeaveGuard | undefined) => {
    setGuard(() => guard)
  }, [])
  const show = useCallback(
    (next: PanelView | undefined) => {
      const apply = () => {
        setView(next)
        if (next !== undefined) {
          setLastView(next)
        }
      }
      if (notesGuard === undefined) {
        apply()
      } else {
        notesGuard(apply)
      }
    },
    [notesGuard],
  )
  const [noteRequest, setNoteRequest] = useState<NoteRequest | undefined>(undefined)
  const report = (error: unknown) => {
    logger.error('conversations:', error)
  }

  const openNotification = useCallback(
    (entry: NotificationEntry) => {
      if (entry.conversation !== undefined && entry.conversation !== '') {
        setActiveId(entry.conversation)
      } else if (entry.view === 'settings') {
        setSettingsSection(undefined)
        setScreen('settings')
      } else if (entry.view === 'costs') {
        show({ kind: 'costs' })
      }
    },
    [setActiveId, show, setSettingsSection],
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

  // Dedicated views of the tool results in the thread (E8-3); a file found
  // opens its preview in the side panel, the tasks show their live state
  // (E8-5), a note opens in the notes panel (E8-7), which guards its own
  // unsaved changes.
  const resultViews = useMemo(() => {
    const openNote = (id: string) => {
      setNoteRequest((prev) => ({ id, seq: (prev?.seq ?? 0) + 1 }))
      const next: PanelView = { kind: 'module', id: 'notes' }
      setView(next)
      setLastView(next)
    }
    return {
      ...fileResultViews({
        onOpen: (path) => {
          show({ kind: 'file', path })
        },
      }),
      // The web search results (E9-3, ADR 0011) need the query of the call.
      'websearch.search': (_data: unknown, call: ToolCall) => renderToolResult(call),
      ...taskResultViews(),
      // Which skill a load used (E18-8).
      ...skillResultViews(),
      ...noteResultViews({ onOpen: openNote }),
      // The scratchpad saved as a note opens in the notes panel (ADR 0052).
      ...scratchpadResultViews({ onOpen: openNote }),
    }
    // setNoteRequest is stable: it is listed for the lint rule
    // react-hooks/preserve-manual-memoization, which infers it as a
    // dependency (there is no React Compiler in the build).
  }, [show, setNoteRequest])

  // The links of the error messages (shared/errors): an outdated toolkit
  // opens its settings section or the guide's update instructions.
  const errorLinks = useMemo<ErrorLinks>(
    () => ({
      openSettings: (section) => {
        if (isSettingsSection(section)) {
          setSettingsModule(undefined)
          setSettingsSection(section)
          setScreen('settings')
        }
      },
      openGuide: (target) => {
        show({ kind: 'help', target })
      },
    }),
    [show, setSettingsModule, setSettingsSection, setScreen],
  )

  const open = (next: SidebarView) => {
    if (next.kind === 'settings') {
      setSettingsModule(undefined)
      setSettingsSection(undefined)
      setScreen('settings')
      return
    }
    if (next.kind === 'module' && next.id === 'notes') {
      if (view?.kind === 'module' && view.id === 'notes') {
        return
      }
      setNoteRequest(undefined)
    }
    show(next)
  }

  let panel: ReactNode
  if (view !== undefined) {
    const close = () => {
      show(undefined)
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
            {MODULE_PANELS[view.id]?.({
              onOpenConversation: setActiveId,
              onOpenSettings: () => {
                open({ kind: 'settings' })
              },
              onOpenModuleSettings: (moduleId) => {
                setSettingsModule(moduleId)
                setSettingsSection(undefined)
                setScreen('settings')
              },
            }) ??
              (view.id === 'tasks' ? (
                <TasksPanel />
              ) : view.id === 'notes' ? (
                <NotesPanel request={noteRequest} onGuardChange={setNotesGuard} />
              ) : (
                <Empty />
              ))}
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
      case 'file':
        panel = (
          <SidePanel icon={<FileText aria-hidden />} title={fileName(view.path)} onClose={close}>
            <FilePreviewPanel key={view.path} path={view.path} />
          </SidePanel>
        )
        break
      case 'conversation':
        // It follows the active conversation.
        panel = (
          <SidePanel icon={<SlidersHorizontal aria-hidden />} title={t('conversationPanel.title')} onClose={close}>
            <ConversationPanel
              conversationId={activeId}
              {...(activeId === undefined
                ? {}
                : {
                    projectField: (
                      <ConversationProject
                        conversationId={activeId}
                        projectId={active?.project ?? ''}
                        projects={projects}
                      />
                    ),
                  })}
              onOpenFile={(path) => {
                show({ kind: 'file', path })
              }}
              modelPicker={<ModelPicker conversationId={activeId} createConversation={createConversationWithId} />}
            />
          </SidePanel>
        )
        break
      case 'settings':
        break
    }
  }

  return (
    <ErrorLinksProvider value={errorLinks}>
      <TooltipProvider>
        <Shell
          banner={<IncognitoIndicator />}
          sidebar={
            <Sidebar
              pendingValidations={0}
              {...(monthCost === undefined ? {} : { monthCost })}
              active={
                screen === 'settings'
                  ? { kind: 'settings' }
                  : screen === 'project' || view?.kind === 'file' || view?.kind === 'conversation'
                    ? undefined
                    : view
              }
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
              projects={
                <ProjectsNav
                  projects={projects}
                  activeProjectId={screen === 'project' ? projectId : undefined}
                  currentProjectId={active?.project}
                  onOpenProject={openProject}
                  renderConversations={(project) => (
                    <ConversationList
                      flat
                      label={t('projects.sidebar.conversationsOf', {
                        name: project.name,
                      })}
                      conversations={conversations.filter((c) => c.project === project.id)}
                      {...listActions}
                    />
                  )}
                />
              }
              conversations={<ConversationList conversations={conversations.filter(inRecent)} {...listActions} />}
              onOpenNotifications={() => undefined}
              onOpen={open}
            />
          }
          header={
            screen === 'project' && projectId !== undefined ? (
              <ProjectHeader
                key={projectId}
                projectId={projectId}
                onDeleted={() => {
                  setScreen('chat')
                }}
                onConversationsDeleted={(ids) => {
                  // The chat leaves a deleted conversation for an empty one.
                  setActive((current) => (current !== undefined && ids.includes(current) ? undefined : current))
                }}
              />
            ) : screen !== 'chat' ? (
              <h1 className="truncate text-[16px] font-semibold tracking-[-0.01em]">
                {screen === 'settings' ? t('settings.title') : t('settings.setup.title')}
              </h1>
            ) : (
              <>
                <h1 className="truncate text-[16px] font-semibold tracking-[-0.01em]">
                  {active === undefined || active.title === '' ? t('conversations.untitled') : active.title}
                </h1>
                <ModelHeader conversationId={activeId} createConversation={createConversationWithId} />
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={t('conversationPanel.open')}
                  aria-pressed={view?.kind === 'conversation'}
                  onClick={() => {
                    show({ kind: 'conversation' })
                  }}
                >
                  <SlidersHorizontal aria-hidden className="size-4" />
                </Button>
                <DetailsToggle showDetails={showDetails} onChange={setShowDetails} />
                <IncognitoControl />
              </>
            )
          }
          panel={panel}
          onOpenPanel={() => {
            setView(lastView)
          }}
        >
          {screen === 'project' && projectId !== undefined ? (
            <ProjectPage
              key={projectId}
              projectId={projectId}
              onOpenConversation={setActiveId}
              onBack={() => {
                setScreen('chat')
              }}
            />
          ) : screen === 'setup' ? (
            <SetupWizard
              onDone={() => {
                setScreen('chat')
              }}
              onOpenGuide={(page) => {
                show({ kind: 'help', target: page })
              }}
            />
          ) : screen === 'settings' ? (
            <SettingsView
              key={`${settingsSection ?? ''}/${settingsModule ?? ''}`}
              renderModuleExtra={renderModuleExtra}
              renderSkills={() => <SkillsSection />}
              onOpenSetup={openSetup}
              onOpenGuide={(target) => {
                show({ kind: 'help', target })
              }}
              {...(settingsModule === undefined
                ? settingsSection === undefined
                  ? {}
                  : { initialSection: settingsSection }
                : { initialSection: 'modules', initialModule: settingsModule })}
            />
          ) : (
            <ChatView
              conversationId={activeId}
              createConversation={createConversationId}
              onConversationCreated={setActiveId}
              resultViews={resultViews}
              skills={enabledSkills}
              showDetails={showDetails}
              onShowSources={() => {
                open({ kind: 'help', target: 'external-content' })
              }}
            />
          )}
        </Shell>
        <IncognitoAnnouncer />
        <Validations />
        <Toaster />
      </TooltipProvider>
    </ErrorLinksProvider>
  )
}
