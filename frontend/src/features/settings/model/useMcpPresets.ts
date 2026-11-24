import { useEffect, useState } from 'react'
import { listMCPPresets, type MCPPresetView } from '../api/mcp'

/**
 * The catalog of MCP servers, reloaded when the servers of the settings
 * change (a preset added or removed).
 */
export function useMcpPresets(servers: readonly unknown[]): readonly MCPPresetView[] {
  const [presets, setPresets] = useState<readonly MCPPresetView[]>([])
  useEffect(() => {
    let live = true
    listMCPPresets()
      .then((p) => {
        if (live) {
          setPresets(p)
        }
      })
      // The catalog is a shortcut: without it, the custom form remains.
      .catch(() => undefined)
    return () => {
      live = false
    }
  }, [servers])
  return presets
}
