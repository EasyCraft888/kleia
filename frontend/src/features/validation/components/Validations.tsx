import { useApprovals } from '../model/useApprovals'
import { ValidationDialog, type ValidationDialogProps } from './ValidationDialog'

/** Mounted once by the shell: shows each pending validation in turn. */
export function Validations({ renderArgumentsForm }: Pick<ValidationDialogProps, 'renderArgumentsForm'>) {
  const { queue, answer } = useApprovals()
  return <ValidationDialog queue={queue} onAnswer={answer} renderArgumentsForm={renderArgumentsForm} />
}
