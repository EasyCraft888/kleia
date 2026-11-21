import { Events } from '@wailsio/runtime'
import type {
  MCPServerDraft,
  MCPServerView,
  MCPToolView,
  MCPVariableView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as MCPService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/mcpservice'

export type { MCPServerDraft, MCPServerView, MCPToolView, MCPVariableView }

// A refusal rejects with an error code (mcp.invalid_server,
// mcp.duplicate_server, mcp.missing_secret…).

/** The servers of the settings, with their status and their tools. */
export async function listMCPServers(): Promise<MCPServerView[]> {
  return (await MCPService.List()) ?? []
}

/** Adds a server; secret values go to the keychain. */
export async function addMCPServer(draft: MCPServerDraft): Promise<void> {
  return MCPService.Add(draft)
}

export async function setMCPServerEnabled(id: string, enabled: boolean): Promise<void> {
  return MCPService.SetEnabled(id, enabled)
}

export async function removeMCPServer(id: string): Promise<void> {
  return MCPService.Remove(id)
}

/** Calls `listener` when the status of a server changes. */
export function onMCPChanged(listener: () => void): () => void {
  return Events.On('mcp:changed', listener)
}
