import { ErrorMessage } from '@/shared/errors'

/** A failure of a tab, from its backend code. */
export function Failure({ error }: { error: unknown }) {
  if (error === undefined) {
    return null
  }
  return (
    <p className="text-[13px] text-destructive">
      <ErrorMessage error={error} />
    </p>
  )
}
