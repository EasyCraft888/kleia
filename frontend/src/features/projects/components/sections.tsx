import type { ComponentType } from 'react'
import type { Project } from '../api/projects'

/** What a section of the project page receives. */
export interface ProjectSectionProps {
  project: Project
  /** Reloads the project after the section saved a change. */
  onChanged: () => void
}

/** One section of the project page (ADR 0082, § Frontend). */
export interface ProjectSection {
  /** A stable id. */
  id: string
  /** The section, which renders its own title from projects.<topic>. */
  Component: ComponentType<ProjectSectionProps>
}

/** The sections of the project page, in their order: none is left (ADR 0086). */
export const SECTIONS: readonly ProjectSection[] = []
