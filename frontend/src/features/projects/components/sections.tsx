import type { ComponentType } from 'react'
import type { Project } from '../api/projects'
import { PermissionsSection } from './sections/PermissionsSection'

/** What a section of the project page receives. */
export interface ProjectSectionProps {
  project: Project
  /** Reloads the project after the section saved a change. */
  onChanged: () => void
}

/** One section of the project page (ADR 0082, § Frontend). */
export interface ProjectSection {
  /** A stable id: "permissions". */
  id: string
  /** The section, which renders its own title from projects.<topic>. */
  Component: ComponentType<ProjectSectionProps>
}

/** The sections of the project page, in their order. */
export const SECTIONS: readonly ProjectSection[] = [{ id: 'permissions', Component: PermissionsSection }]
