import { useErrorMessage } from './useErrorMessage'

/** Shows an error from its backend code, in the active locale. */
export function ErrorMessage({ error }: { error: unknown }) {
  const message = useErrorMessage()
  return <span role="alert">{message(error)}</span>
}
