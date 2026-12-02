import { Events } from '@wailsio/runtime'
import * as ProjectService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice'

/** A project (wails.ProjectView, ADR 0082). */
export interface Project {
  id: string
  name: string
  archived: boolean
  createdAt: Date
  updatedAt: Date
}

/** A conversation of a project (wails.ConversationSummary). */
export interface ProjectConversation {
  id: string
  title: string
  pinned: boolean
  tainted: boolean
  updatedAt: Date
}

/** What moving a conversation dropped from its own settings. */
export interface MoveReport {
  droppedRules: string[]
  droppedGrants: string[]
}

/** What deleting a project does with its conversations ("" when it has none). */
export type DeleteMode = '' | 'move_out' | 'delete_conversations'

interface ProjectRow {
  id: string
  name: string
  archived: boolean
  createdAt: string
  updatedAt: string
}

interface ConversationRow {
  id: string
  title: string
  pinned: boolean
  tainted: boolean
  updatedAt: string
}

function fromProject(row: ProjectRow): Project {
  return {
    ...row,
    createdAt: new Date(row.createdAt),
    updatedAt: new Date(row.updatedAt),
  }
}

function fromConversation(row: ConversationRow): ProjectConversation {
  return { id: row.id, title: row.title, pinned: row.pinned, tainted: row.tainted, updatedAt: new Date(row.updatedAt) }
}

/** Every project, archived ones included, by name. */
export async function listProjects(): Promise<Project[]> {
  return ((await ProjectService.List()) ?? []).map(fromProject)
}

/** One project; rejects with project.not_found. */
export async function getProject(id: string): Promise<Project> {
  return fromProject(await ProjectService.Get(id))
}

/** Creates a project; rejects with project.name_empty, name_too_long or name_taken. */
export async function createProject(name: string): Promise<Project> {
  return fromProject(await ProjectService.Create(name))
}

export async function renameProject(id: string, name: string): Promise<void> {
  await ProjectService.Rename(id, name)
}

export async function setProjectArchived(id: string, archived: boolean): Promise<void> {
  await ProjectService.SetArchived(id, archived)
}

/** Deletes a project; with conversations and no mode, rejects with project.not_empty. */
export async function deleteProject(id: string, mode: DeleteMode): Promise<void> {
  await ProjectService.Delete(id, mode)
}

/** The conversations of a project, pinned first, then the most recent. */
export async function projectConversations(id: string): Promise<ProjectConversation[]> {
  return ((await ProjectService.Conversations(id)) ?? []).map(fromConversation)
}

/** Creates a conversation in the project and makes it current. */
export async function createProjectConversation(id: string): Promise<ProjectConversation> {
  return fromConversation(await ProjectService.CreateConversation(id))
}

/** Moves a conversation into the project, "" for out of any. */
export async function moveConversation(conversation: string, project: string): Promise<MoveReport> {
  const report = await ProjectService.MoveConversation(conversation, project)
  return {
    droppedRules: report.droppedRules ?? [],
    droppedGrants: report.droppedGrants ?? [],
  }
}

/** Calls `listener` whenever the backend changes the projects. */
export function onProjectsChanged(listener: () => void): () => void {
  return Events.On('projects:changed', listener)
}

/**
 * Calls `listener` whenever the conversation list changes (one created,
 * renamed, moved or deleted): the conversations of a project follow it.
 */
export function onConversationsChanged(listener: () => void): () => void {
  return Events.On('conversations:changed', listener)
}
