import { useCallback, useEffect, useRef, useState } from 'react'
import { getProject, listProjects, onProjectsChanged, type Project } from '../api/projects'
import { logger } from '@/shared/logging'

export interface ProjectsState {
  /** Every project, archived ones included, by name. */
  projects: readonly Project[]
  /**
   * The list answered at least once (an empty list when it failed): until
   * then, which conversations belong to a known project is unknown.
   */
  loaded: boolean
}

/** Every project, archived ones included, reloaded whenever they change. */
export function useProjects(): ProjectsState {
  const [state, setState] = useState<ProjectsState>({ projects: [], loaded: false })
  // Only the answer of the latest call is kept: calls may overlap.
  const latest = useRef(0)
  const reload = useCallback(() => {
    latest.current++
    const call = latest.current
    listProjects()
      .then((projects) => {
        if (call === latest.current) {
          setState({ projects, loaded: true })
        }
      })
      .catch((error: unknown) => {
        logger.error('projects:', error)
        if (call === latest.current) {
          setState((prev) => ({ projects: prev.projects, loaded: true }))
        }
      })
  }, [])
  useEffect(() => {
    reload()
    return onProjectsChanged(reload)
  }, [reload])
  return state
}

export interface ProjectState {
  project: Project | undefined
  error: unknown
  reload: () => void
}

/** One project, reloaded whenever the projects change. */
export function useProject(id: string): ProjectState {
  const [project, setProject] = useState<Project | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const [seq, setSeq] = useState(0)
  const reload = useCallback(() => {
    setSeq((n) => n + 1)
  }, [])
  useEffect(() => onProjectsChanged(reload), [reload])
  useEffect(() => {
    let active = true
    getProject(id)
      .then((p) => {
        if (active) {
          setProject(p)
          setError(undefined)
        }
      })
      .catch((failure: unknown) => {
        if (active) {
          setError(failure)
        }
      })
    return () => {
      active = false
    }
  }, [id, seq])
  return { project, error, reload }
}
