import type { ModelEntry } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import type {
  AccountCheckView,
  AgentProfileView,
  AgentView,
  AccountKindView,
  AccountTestView,
  AccountView,
  BudgetView,
  ConnectView,
  ContaminationView,
  GrantView,
  IdentityView,
  IncognitoView,
  ModuleView,
  NotificationsView,
  PermissionView,
  ProviderTestView,
  ProviderView,
  SettingsView,
  SubAgentsView,
  ToolView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as ModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice'
import * as SettingsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice'

export type {
  AccountCheckView,
  AgentProfileView,
  AgentView,
  AccountKindView,
  AccountTestView,
  AccountView,
  BudgetView,
  ConnectView,
  ContaminationView,
  GrantView,
  IdentityView,
  IncognitoView,
  ModelEntry,
  ModuleView,
  NotificationsView,
  PermissionView,
  ProviderTestView,
  ProviderView,
  SettingsView,
  SubAgentsView,
  ToolView,
}

export async function loadSettings(): Promise<SettingsView> {
  return SettingsService.Get()
}

/** Opens the native folder picker, for a folder constraint: "" when cancelled. */
export async function pickFolder(): Promise<string> {
  return SettingsService.PickFolder()
}

/** Opens the native file dialog of the default presentation template (.pptx, .potx): "" when cancelled. */
export async function pickPresentationTemplate(): Promise<string> {
  return SettingsService.PickPresentationTemplate()
}

export async function listModels(): Promise<ModelEntry[]> {
  return (await ModelService.List()) ?? []
}

/**
 * Tests the connection to a provider (F1-4): its server lists the models it
 * offers, with no token spent. The result is also kept in the settings, as
 * the provider's last test.
 */
export async function testProvider(id: string): Promise<ProviderTestView> {
  return SettingsService.TestProvider(id)
}

export const saveSettings = {
  permissions: (rules: PermissionView[]) => SettingsService.SavePermissions(rules),
  /** The dedicated permissions of contaminated conversations (ADR 0079). */
  contaminatedGrants: (grants: GrantView[]) => SettingsService.SaveContaminatedGrants(grants),
  folders: (folders: string[]) => SettingsService.SaveFolders(folders),
  /** Where the files the assistant makes land (ADR 0088). */
  artifactsFolder: (folder: string) => SettingsService.SaveArtifactsFolder(folder),
  /** The default presentation template (F7-10); "" clears it. */
  presentationTemplate: (path: string) => SettingsService.SavePresentationTemplate(path),
  notifications: (n: NotificationsView) => SettingsService.SaveNotifications(n),
  /** The summary of the commands to confirm (ADR 0070). */
  explainCommands: (on: boolean) => SettingsService.SaveExplainCommands(on),
  incognito: (v: IncognitoView) => SettingsService.SaveIncognito(v),
  contamination: (v: ContaminationView) => SettingsService.SaveContamination(v),
  budget: (b: BudgetView) => SettingsService.SaveBudget(b),
  subAgents: (v: SubAgentsView) => SettingsService.SaveSubAgents(v),
  /** Turns an agent of the catalog on or off (E39-2). */
  subAgentEnabled: (name: string, enabled: boolean) => SettingsService.SetSubAgentEnabled(name, enabled),
  /** The user's own agents (E39-3): an empty model is the conversation's. */
  createAgent: (profile: AgentProfileView) => SettingsService.CreateSubAgent(profile),
  updateAgent: (name: string, profile: AgentProfileView) => SettingsService.UpdateSubAgent(name, profile),
  deleteAgent: (name: string) => SettingsService.DeleteSubAgent(name),
  /** "Write with help" (E39-4): the draft of the agent described, not saved. */
  draftAgent: (description: string) => SettingsService.DraftSubAgent(description),
  defaultModel: (name: string) => SettingsService.SaveDefaultModel(name),
  providerModels: (id: string, models: string[]) => SettingsService.SaveProviderModels(id, models),
  /** Saves a provider's key, then tests it: the result of the test (F1-4). */
  providerKey: (id: string, key: string) => SettingsService.SaveProviderKey(id, key),
  /** Deletes a provider's key from the system keychain (F1-4). */
  removeProviderKey: (id: string) => SettingsService.RemoveProviderKey(id),
  providerURL: (id: string, url: string) => SettingsService.SaveProviderURL(id, url),
}

export async function listModules(): Promise<ModuleView[]> {
  return (await SettingsService.Modules()) ?? []
}

export async function saveModuleConfig(id: string, config: unknown, enabled: boolean): Promise<void> {
  await SettingsService.SaveModuleConfig(id, config, enabled)
}

/** The accounts of a module (ADR 0019): the config is sent as typed. */
export const accountsApi = {
  add: async (module: string, id: string, kind: string, config: unknown): Promise<void> => {
    await SettingsService.AddAccount(module, id, kind, config)
  },
  update: async (module: string, id: string, config: unknown): Promise<void> => {
    await SettingsService.UpdateAccount(module, id, config)
  },
  remove: async (module: string, id: string): Promise<void> => {
    await SettingsService.DeleteAccount(module, id)
  },
  test: async (module: string, id: string, kind: string, config: unknown): Promise<AccountCheckView[]> =>
    (await SettingsService.TestAccount(module, id, kind, config)).checks ?? [],
  /**
   * Signs the account in as typed (ADR 0028); cancelling the call cancels
   * the sign-in in the backend.
   */
  connect: (module: string, id: string, kind: string, config: unknown): Cancellable<ConnectView> =>
    SettingsService.ConnectAccount(module, id, kind, config),
  /** Drops the sign-in of an account not saved yet. */
  discard: async (module: string, id: string): Promise<void> => {
    await SettingsService.DiscardConnection(module, id)
  },
}

/** A binding call that can be cancelled. */
export type Cancellable<T> = Promise<T> & { cancel: () => void }
