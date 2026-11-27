import { Events } from '@wailsio/runtime'
import {
  State,
  type AccountProgress,
  type Failure,
  type Progress,
} from '@/bindings/github.com/easycraft/kleia/internal/modules/knowledge/models'
import type {
  KnowledgeContactAccountView,
  KnowledgeContactLabelView,
  KnowledgeContactPickView,
  KnowledgeEmailAccountView,
  KnowledgeEmailSourceView,
  KnowledgeEmbedderTestView,
  KnowledgeEmbedderView,
  KnowledgeProviderView,
  KnowledgeScopeView,
  KnowledgeSourceView,
  KnowledgeStoreStateView,
  KnowledgeStoreView,
  KnowledgeView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as KnowledgeService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice'
import { Code } from '@/bindings/github.com/easycraft/kleia/internal/errcode/models'

/** The code of an email rule naming a contact or a group that no longer resolves (ADR 0081). */
export const CONTACT_UNRESOLVED = Code.KnowledgeContactUnresolved

export { State as IndexerState }
export type {
  AccountProgress,
  Failure,
  KnowledgeContactAccountView,
  KnowledgeContactLabelView,
  KnowledgeContactPickView,
  KnowledgeEmailAccountView,
  KnowledgeEmailSourceView,
  KnowledgeEmbedderTestView,
  KnowledgeEmbedderView,
  KnowledgeProviderView,
  KnowledgeScopeView,
  KnowledgeSourceView,
  KnowledgeStoreStateView,
  KnowledgeStoreView,
  KnowledgeView,
  Progress,
}

// A refusal rejects with an error code (knowledge.invalid_source,
// knowledge.invalid_embedder, knowledge.embedder_dimensions_mismatch,
// settings.unknown_provider…). A pass with no embedder chosen fails with
// embedding.not_configured.

/** The semantic search section: sources, embedder, progress, store. */
export async function getKnowledge(): Promise<KnowledgeView> {
  return KnowledgeService.Get()
}

/** Opens the native picker; the files and folders picked, none if cancelled. */
export async function chooseSources(): Promise<string[]> {
  return (await KnowledgeService.Choose()) ?? []
}

// Scopes (ADR 0064): every change is saved and starts an indexing pass. A
// refusal rejects with its code (knowledge.default_scope_locked,
// knowledge.invalid_scope_name, knowledge.scope_not_found…).

/** Creates an empty scope named `name`. */
export async function createScope(name: string): Promise<KnowledgeScopeView> {
  return KnowledgeService.CreateScope(name)
}

export async function renameScope(id: string, name: string): Promise<void> {
  return KnowledgeService.RenameScope(id, name)
}

/** Deletes a scope; never the default one. */
export async function deleteScope(id: string): Promise<void> {
  return KnowledgeService.DeleteScope(id)
}

/** Adds files or folders to a scope. */
export async function addScopeSources(id: string, paths: string[]): Promise<void> {
  return KnowledgeService.AddScopeSources(id, paths)
}

/** Adds every item of a kind with no reference (the notes) to a scope. */
export async function addScopeKind(id: string, kind: string): Promise<void> {
  return KnowledgeService.AddScopeKind(id, kind)
}

export async function removeScopeKind(id: string, kind: string): Promise<void> {
  return KnowledgeService.RemoveScopeKind(id, kind)
}

export async function removeScopeSource(id: string, path: string): Promise<void> {
  return KnowledgeService.RemoveScopeSource(id, path)
}

/** Leaves files or folders inside a folder source of a scope out of it. */
export async function excludePaths(id: string, source: string, paths: string[]): Promise<void> {
  return KnowledgeService.ExcludePaths(id, source, paths)
}

/** Takes back into a source a path it excluded. */
export async function includePath(id: string, source: string, path: string): Promise<void> {
  return KnowledgeService.IncludePath(id, source, path)
}

// Email sources (ADR 0068): the mail of an account and its rules. A refusal
// rejects with its code (knowledge.unknown_account,
// knowledge.invalid_rule_value, knowledge.source_not_found…).

/** A rule of a source: a dimension (folder, sender, since) and its value. */
export interface Rule {
  dimension: string
  value: string
}

/** An email source as the settings show and save it. */
export interface EmailSource {
  account: string
  include: Rule[]
  exclude: Rule[]
}

const toScopeSource = (src: EmailSource, kind = 'email') => ({
  Kind: kind,
  Ref: src.account,
  Include: src.include.map((r) => ({ Dimension: r.dimension, Value: r.value })),
  Exclude: src.exclude.map((r) => ({ Dimension: r.dimension, Value: r.value })),
})

/** The email accounts, each indexable or with the code of why not. */
export async function emailAccounts(): Promise<KnowledgeEmailAccountView[]> {
  return (await KnowledgeService.EmailAccounts()) ?? []
}

/** The folders of an account, read from its server. */
export async function emailFolders(account: string): Promise<string[]> {
  return (await KnowledgeService.EmailFolders(account)) ?? []
}

/** Adds an email source to a scope. */
export async function addEmailSource(id: string, source: EmailSource): Promise<void> {
  return KnowledgeService.AddEmailSource(id, toScopeSource(source))
}

/** Replaces the email source `old` of a scope with `next`. */
export async function replaceEmailSource(id: string, old: EmailSource, next: EmailSource): Promise<void> {
  return KnowledgeService.ReplaceEmailSource(id, toScopeSource(old), toScopeSource(next))
}

/** Removes an email source from a scope. */
export async function removeEmailSource(id: string, source: EmailSource): Promise<void> {
  return KnowledgeService.RemoveEmailSource(id, toScopeSource(source))
}

// Contact sources (ADR 0081): the contacts of an account, with rules on
// their groups, in the shape of an email source; and the contacts and groups
// an email rule may name. A refusal rejects with its code
// (knowledge.invalid_rule_value, contacts.unreachable…).

/** The contacts accounts turned on. */
export async function contactAccounts(): Promise<KnowledgeContactAccountView[]> {
  return (await KnowledgeService.ContactAccounts()) ?? []
}

/** The groups of a contacts account, read from its source. */
export async function contactGroups(account: string): Promise<KnowledgeContactPickView[]> {
  return (await KnowledgeService.ContactGroups(account)) ?? []
}

/** The contacts, then the groups, that match `text`, across the accounts. */
export async function lookupContacts(text: string): Promise<KnowledgeContactPickView[]> {
  return (await KnowledgeService.ContactLookup(text)) ?? []
}

/**
 * The labels of the contacts and groups the rules name, in order: a name
 * when found, else the status "gone" (it no longer resolves) or
 * "unreadable" (its source could not be read).
 */
export async function contactLabels(rules: Rule[]): Promise<KnowledgeContactLabelView[]> {
  return (await KnowledgeService.ContactLabels(rules)) ?? []
}

/** Adds a contact source to a scope. */
export async function addContactSource(id: string, source: EmailSource): Promise<void> {
  return KnowledgeService.AddContactSource(id, toScopeSource(source, 'contact'))
}

/** Replaces the contact source `old` of a scope with `next`. */
export async function replaceContactSource(id: string, old: EmailSource, next: EmailSource): Promise<void> {
  return KnowledgeService.ReplaceContactSource(id, toScopeSource(old, 'contact'), toScopeSource(next, 'contact'))
}

/** Removes a contact source from a scope. */
export async function removeContactSource(id: string, source: EmailSource): Promise<void> {
  return KnowledgeService.RemoveContactSource(id, toScopeSource(source, 'contact'))
}

/** Chooses the embedder; an empty provider is none (semantic search off). */
export async function setEmbedder(embedder: KnowledgeEmbedderView): Promise<void> {
  return KnowledgeService.SetEmbedder(embedder)
}

/** Sends one probe text to the provider's model: the size of its vectors. Saves nothing. */
export async function testEmbedder(embedder: KnowledgeEmbedderView): Promise<KnowledgeEmbedderTestView> {
  return KnowledgeService.TestEmbedder(embedder)
}

/** Chooses the vector store; kind "" is the local index. Starts a full pass. */
export async function setStore(store: KnowledgeStoreView): Promise<void> {
  return KnowledgeService.SetStore(store)
}

/** Writes the vector store's key to the keychain. */
export async function setStoreKey(key: string): Promise<void> {
  return KnowledgeService.SetStoreKey(key)
}

/** Tests the store of the form, reading only; the typed key, if any, is used. Saves nothing. */
export async function testStore(store: KnowledgeStoreView): Promise<void> {
  return KnowledgeService.TestStore(store)
}

/** Calls `listener` with every progress of the indexer. */
export function onKnowledgeProgress(listener: (p: Progress) => void): () => void {
  return Events.On('knowledge:progress', (event) => {
    listener(event.data as Progress)
  })
}
