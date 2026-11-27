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
  /** Plugins this one depends on, each with the version range it needs. */
  dependencies: PluginDependency[]
  /** Tools of those dependencies the plugin may call. */
  dependencyTools: string[]
}

export interface PluginDependency {
  id: string
  version: string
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
    dependencies: (got.dependencies ?? []).map((dep) => ({ id: dep.id, version: dep.version })),
    dependencyTools: got.dependencyTools ?? [],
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
