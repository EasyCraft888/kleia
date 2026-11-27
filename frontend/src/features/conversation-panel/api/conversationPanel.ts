import { Events } from '@wailsio/runtime'
import type {
  ConstraintsView,
  ConversationAttachment,
  ConversationFile,
  ConversationScopeView,
  ConversationSettingsView,
  ConversationToolView,
  GrantView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as SettingsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice'
import * as FilesService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice'

export type {
  ConstraintsView,
  ConversationAttachment,
  ConversationFile,
  ConversationScopeView,
  ConversationSettingsView,
  ConversationToolView,
  GrantView,
}

/** The settings of one conversation (instructions, scope; E26-2). */
export async function conversationSettings(id: string): Promise<ConversationSettingsView> {
  return SettingsService.Get(id)
}

/** Every registered tool with its level in the conversation (E26-4). */
export async function conversationTools(id: string): Promise<ConversationToolView[]> {
  return (await SettingsService.Tools(id)) ?? []
}

/**
 * Gives one tool a level in the conversation. A level looser than the
 * user's rejects with settings.above_ceiling.
 */
export async function setToolLevel(id: string, tool: string, level: string): Promise<void> {
  await SettingsService.SetToolLevel(id, tool, level)
}

/**
 * Gives one tool constraints in the conversation (ADR 0079); null removes
 * them. Invalid ones reject with settings.invalid_constraint.
 */
export async function setToolConstraints(id: string, tool: string, constraints: ConstraintsView | null): Promise<void> {
  await SettingsService.SetToolConstraints(id, tool, constraints)
}

/** The configured email accounts, for an account constraint. */
export async function emailAccounts(): Promise<string[]> {
  return (await SettingsService.Accounts()) ?? []
}

/** Opens the native folder picker, for a folder constraint: "" when cancelled. */
export async function pickFolder(): Promise<string> {
  return SettingsService.PickFolder()
}

/**
 * Replaces the dedicated permissions the conversation holds (ADR 0079): the
 * tools that run without asking in it, even once contaminated.
 */
export async function setContaminatedGrants(id: string, grants: GrantView[]): Promise<void> {
  await SettingsService.SetContaminatedGrants(id, grants)
}

/** Replaces the conversation's rules by the user's current ones. */
export async function resetPermissions(id: string): Promise<void> {
  await SettingsService.ResetPermissions(id)
}

/** Replaces the conversation's own instructions. */
export async function setInstructions(id: string, text: string): Promise<void> {
  await SettingsService.SetInstructions(id, text)
}

/** The named search scopes a conversation may choose (E26-8). */
export async function searchScopes(): Promise<ConversationScopeView[]> {
  return (await SettingsService.Scopes()) ?? []
}

/** Chooses the conversation's search scope, "" for the user's default. */
export async function setScope(id: string, scope: string): Promise<void> {
  await SettingsService.SetScope(id, scope)
}

/** What the Files tab lists. */
export interface ConversationFiles {
  files: ConversationFile[]
  attachments: ConversationAttachment[]
}

/** The files the conversation wrote and the ones attached to it (E26-7). */
export async function conversationFiles(id: string): Promise<ConversationFiles> {
  const files = await FilesService.ConversationFiles(id)
  return { files: files.files ?? [], attachments: files.attachments ?? [] }
}

/** Calls `listener` when what a conversation holds may have changed. */
export function onConversationChanged(listener: () => void): () => void {
  const offList = Events.On('conversations:changed', listener)
  const offAgent = Events.On('agent:event', (event) => {
    if (event.data.kind === 'finished') {
      listener()
    }
  })
  return () => {
    offList()
    offAgent()
  }
}
