import { useApprovals } from '../model/useApprovals'
import { ValidationDialog } from './ValidationDialog'

/** Mounted once by the shell: shows each pending validation in turn. */
export function Validations() {
  const { queue, answer } = useApprovals()
  return <ValidationDialog queue={queue} onAnswer={answer} />
}
