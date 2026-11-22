import type {
  InstalledPlugin as BoundPlugin,
  PluginPreview as BoundPreview,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as PluginService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/pluginservice'

export type PluginClass = 'local' | 'unknown' | 'trusted'

export interface InstalledPlugin {
  id: string
  enabled: boolean
}

export interface InstallPreview {
  id: string
  class: PluginClass
  accepted: boolean
  tools: string[]
  moduleTools: string[]
}

function pluginClass(value: string): PluginClass {
  if (value === 'unknown' || value === 'trusted') {
    return value
  }
  return 'local'
}

function previewOf(got: BoundPreview): InstallPreview {
  return {
    id: got.id,
    class: pluginClass(got.class),
    accepted: got.accepted,
    tools: got.tools ?? [],
    moduleTools: got.moduleTools ?? [],
  }
}

export async function listInstalled(): Promise<InstalledPlugin[]> {
  const listed = (await PluginService.List()) ?? []
  return listed.map((plugin: BoundPlugin) => ({ id: plugin.id, enabled: plugin.enabled }))
}

export async function previewInstall(): Promise<InstallPreview> {
  return previewOf(await PluginService.Preview())
}

export async function acceptInstall(): Promise<void> {
  await PluginService.Accept()
}

export async function cancelInstall(): Promise<void> {
  await PluginService.Cancel()
}
