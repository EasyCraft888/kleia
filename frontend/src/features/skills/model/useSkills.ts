import { useCallback, useEffect, useState } from 'react'
import { deleteSkill, listSkills, onSkillsChanged, setSkillEnabled, type Skill } from '../api/skills'

export interface SkillsState {
  /** undefined until the first list arrives. */
  skills: readonly Skill[] | undefined
  /** The last failure, until the next success. */
  error: unknown
  setEnabled: (name: string, enabled: boolean) => void
  remove: (name: string) => void
  reload: () => void
}

/** The skills; every change, failed or not, reloads them, and so does skills:changed. */
export function useSkills(): SkillsState {
  const [skills, setSkills] = useState<readonly Skill[] | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    listSkills()
      .then(setSkills)
      .catch((err: unknown) => {
        setError(err)
      })
  }, [])

  useEffect(() => {
    reload()
    return onSkillsChanged(reload)
  }, [reload])

  const act = useCallback(
    (action: Promise<void>) => {
      action
        .then(() => {
          setError(undefined)
        })
        .catch((err: unknown) => {
          setError(err)
        })
        .finally(reload)
    },
    [reload],
  )

  const setEnabled = useCallback(
    (name: string, enabled: boolean) => {
      act(setSkillEnabled(name, enabled))
    },
    [act],
  )
  const remove = useCallback(
    (name: string) => {
      act(deleteSkill(name))
    },
    [act],
  )

  return { skills, error, setEnabled, remove, reload }
}
