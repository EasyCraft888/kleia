import type { EngineAssets } from './engine'

interface Manifest {
  packages: string[]
  wheels: string[]
  files: string[]
}

let loading: Promise<EngineAssets> | undefined

/**
 * Pyodide and its libraries, read once from the application's assets
 * (public/pyodide, from pyodide.lock.json). The frame never fetches them
 * itself: its policy forbids every request.
 */
export function loadPyodideAssets(base = '/pyodide/'): Promise<EngineAssets> {
  loading ??= (async () => {
    const response = await fetch(`${base}manifest.json`)
    if (!response.ok) {
      throw new Error(`pyodide manifest: HTTP ${String(response.status)}`)
    }
    const manifest = (await response.json()) as Manifest
    const entries = await Promise.all(
      manifest.files.map(async (path) => {
        const file = await fetch(base + path)
        if (!file.ok) {
          throw new Error(`pyodide ${path}: HTTP ${String(file.status)}`)
        }
        return [path, await file.arrayBuffer()] as const
      }),
    )
    return { files: Object.fromEntries(entries), packages: manifest.packages, wheels: manifest.wheels }
  })()
  loading.catch(() => {
    loading = undefined
  })
  return loading
}
