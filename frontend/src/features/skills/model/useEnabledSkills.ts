import { useMemo } from 'react'
import { useSkills } from './useSkills'

/** The enabled skills, name and description: what the composer offers. */
export function useEnabledSkills(): readonly { name: string; description: string }[] {
  const { skills } = useSkills()
  return useMemo(
    () => (skills ?? []).filter((s) => s.enabled).map((s) => ({ name: s.name, description: s.description })),
    [skills],
  )
}
