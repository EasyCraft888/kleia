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

/**
 * Signs an OAuth server in (ADR 0044): the consent page opens in the
 * browser; resolves once the session is in the keychain. Rejects with
 * mcp.sign_in_denied, mcp.sign_in_timeout, mcp.sign_in_cancelled,
 * mcp.oauth_unsupported or mcp.sign_in_failed.
 */
export async function signInMCPServer(id: string): Promise<void> {
  return MCPService.SignIn(id)
}

/** The redirect URI to register for an OAuth client of the user's own. */
export async function mcpOAuthRedirect(): Promise<string> {
  return MCPService.OAuthRedirect()
}

/** Cancels the sign-in in progress for a server. */
export async function cancelMCPSignIn(id: string): Promise<void> {
  return MCPService.CancelSignIn(id)
}

/** Removes the OAuth session of a server. */
export async function signOutMCPServer(id: string): Promise<void> {
  return MCPService.SignOut(id)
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
