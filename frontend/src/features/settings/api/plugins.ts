// The install screen reads this module. The Go installer is driven by the
// acceptance tests; these functions are the screen's data until a binding
// is generated for it.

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

export function listInstalled(): Promise<InstalledPlugin[]> {
  return Promise.resolve([])
}

export function previewInstall(): Promise<InstallPreview> {
  return Promise.reject(new Error('internal'))
}

export function acceptInstall(): Promise<void> {
  return Promise.reject(new Error('internal'))
}

export function cancelInstall(): Promise<void> {
  return Promise.reject(new Error('internal'))
}
