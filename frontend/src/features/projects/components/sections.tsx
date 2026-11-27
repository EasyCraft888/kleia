import type { ComponentType } from 'react'
import type { Project } from '../api/projects'
import { PermissionsSection } from './sections/PermissionsSection'
import { InstructionsSection } from './sections/InstructionsSection'
import { ScopeSection } from './sections/ScopeSection'
import { FoldersSection } from './sections/FoldersSection'
import { ItemsSection } from './sections/ItemsSection'

/** What a section of the project page receives. */
export interface ProjectSectionProps {
  project: Project
  /** Reloads the project after the section saved a change. */
  onChanged: () => void
}

/** One section of the project page (ADR 0082, § Frontend). */
export interface ProjectSection {
  /** A stable id: E30-3 "permissions", E30-4 "scope", E30-5 "folders"… */
  id: string
  /** The section, which renders its own title from projects.<topic>. */
  Component: ComponentType<ProjectSectionProps>
}

/**
 * The sections of the project page, in their order. Each ticket of E30
 * adds one file components/sections/<Topic>Section.tsx and one entry here.
 */
export const SECTIONS: readonly ProjectSection[] = [
  { id: 'permissions', Component: PermissionsSection },
  { id: 'scope', Component: ScopeSection },
  { id: 'instructions', Component: InstructionsSection },
  { id: 'folders', Component: FoldersSection },
  { id: 'items', Component: ItemsSection },
]
