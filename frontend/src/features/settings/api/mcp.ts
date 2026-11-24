import { Events } from '@wailsio/runtime'
import type {
  MCPPresetInputView,
  MCPPresetView,
  MCPServerDraft,
  MCPServerView,
  MCPToolView,
  MCPVariableView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as MCPService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/mcpservice'

export type { MCPPresetInputView, MCPPresetView, MCPServerDraft, MCPServerView, MCPToolView, MCPVariableView }

// A refusal rejects with an error code (mcp.invalid_server,
// mcp.duplicate_server, mcp.missing_secret, mcp.unknown_preset…).

/** The servers of the settings, with their status and their tools. */
export async function listMCPServers(): Promise<MCPServerView[]> {
  return (await MCPService.List()) ?? []
}

/** Adds a server; secret values go to the keychain. */
export async function addMCPServer(draft: MCPServerDraft): Promise<void> {
  return MCPService.Add(draft)
}

/** The catalog of well-known servers (ADR 0043). */
export async function listMCPPresets(): Promise<MCPPresetView[]> {
  return (await MCPService.Presets()) ?? []
}

/** Adds a server of the catalog with the values typed, by input name. */
export async function addMCPPreset(id: string, values: Record<string, string>): Promise<void> {
  return MCPService.AddPreset(id, values)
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
