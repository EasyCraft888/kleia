import type { ModelEntry } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import type {
  BudgetView,
  NotificationsView,
  PermissionView,
  ProviderView,
  SettingsView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as ModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice'
import * as SettingsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice'

export type { BudgetView, ModelEntry, NotificationsView, PermissionView, ProviderView, SettingsView }

export async function loadSettings(): Promise<SettingsView> {
  return SettingsService.Get()
}

export async function listModels(): Promise<ModelEntry[]> {
  return (await ModelService.List()) ?? []
}

export const saveSettings = {
  permissions: (rules: PermissionView[]) => SettingsService.SavePermissions(rules),
  folders: (folders: string[]) => SettingsService.SaveFolders(folders),
  notifications: (n: NotificationsView) => SettingsService.SaveNotifications(n),
  budget: (b: BudgetView) => SettingsService.SaveBudget(b),
  defaultModel: (name: string) => SettingsService.SaveDefaultModel(name),
  providerModels: (id: string, models: string[]) => SettingsService.SaveProviderModels(id, models),
  providerKey: (id: string, key: string) => SettingsService.SaveProviderKey(id, key),
}
