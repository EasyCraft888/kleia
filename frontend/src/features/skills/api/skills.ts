import { Events } from '@wailsio/runtime'
import type {
  SkillDetail,
  SkillDraft,
  SkillFileText,
  SkillView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as SkillsService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/skillsservice'

// A refusal rejects with an error code (skills.not_found, skills.invalid_name…).

/** A skill of the user (wails.SkillView). */
export interface Skill {
  name: string
  description: string
  version: string
  enabled: boolean
  origin: 'created' | 'imported'
  /** The file an imported skill came from; '' if unknown. */
  source: string
  /** When an imported skill was imported; undefined if unknown. */
  importedAt: Date | undefined
  allowedTools: readonly string[]
  resources: readonly string[]
}

function fromView(v: SkillView): Skill {
  return {
    name: v.name,
    description: v.description,
    version: v.version,
    enabled: v.enabled,
    origin: v.origin === 'created' ? 'created' : 'imported',
    source: v.source,
    importedAt: v.importedAt === '' ? undefined : new Date(v.importedAt),
    allowedTools: v.allowedTools ?? [],
    resources: v.resources ?? [],
  }
}

/** Every skill, by name. */
export async function listSkills(): Promise<Skill[]> {
  return ((await SkillsService.List()) ?? []).map(fromView)
}

export async function setSkillEnabled(name: string, enabled: boolean): Promise<void> {
  await SkillsService.SetEnabled(name, enabled)
}

export async function deleteSkill(name: string): Promise<void> {
  await SkillsService.Delete(name)
}

/**
 * Calls `listener` when the skills may have changed: the backend signals
 * every write; a hand edit of the skills folder is caught when the window
 * gets the focus back.
 */
export function onSkillsChanged(listener: () => void): () => void {
  const off = Events.On('skills:changed', listener)
  window.addEventListener('focus', listener)
  return () => {
    off()
    window.removeEventListener('focus', listener)
  }
}

/** A resource file of a skill, as text. */
export type SkillFile = SkillFileText

/** A skill opened in the editor. */
export interface SkillContent {
  skill: Skill
  instructions: string
  files: SkillFile[]
}

/** What the editor saves. */
export type SkillDraftInput = Omit<SkillDraft, 'files'> & { files: SkillFile[] }

export async function getSkill(name: string): Promise<SkillContent> {
  const d: SkillDetail = await SkillsService.Get(name)
  return { skill: fromView(d), instructions: d.instructions, files: d.files ?? [] }
}

/** Creates a skill (original '') or replaces the skill original. */
export async function saveSkill(original: string, draft: SkillDraftInput): Promise<Skill> {
  return fromView(await SkillsService.Save(original, draft))
}

/** A skill reviewed before import; token is '' when the user cancelled the picker. */
export interface SkillImport {
  token: string
  source: string
  name: string
  description: string
  version: string
  allowedTools: readonly string[]
  instructions: string
  files: readonly string[]
}

/** Opens the native picker and reads the chosen skill, nothing written. */
export async function reviewImport(): Promise<SkillImport> {
  const r = await SkillsService.Review()
  return { ...r, allowedTools: r.allowedTools ?? [], files: r.files ?? [] }
}

/** Adds the reviewed skill, disabled. */
export async function importSkill(token: string): Promise<void> {
  await SkillsService.Import(token)
}

/** Drops a reviewed skill the user did not import. */
export async function discardImport(token: string): Promise<void> {
  await SkillsService.Discard(token)
}
