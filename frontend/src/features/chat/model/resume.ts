/**
 * The codes whose cause does not pass by retrying (F1-2): a refused key or
 * an unknown model. Their message links to the providers' settings instead.
 */
const NOT_RETRIED: ReadonlySet<string> = new Set(['model.unauthorized', 'model.not_found'])

/**
 * The action that resumes a failed turn, decided from its error code (ADR
 * 0089, F1-2): "continue" after the turn limit, nothing for a cause that
 * retrying cannot fix, "retry" otherwise. Never run without the user's
 * click.
 */
export function resumeAction(code: string): 'retry' | 'continue' | undefined {
  if (code === 'agent.turn_limit') {
    return 'continue'
  }
  return NOT_RETRIED.has(code) ? undefined : 'retry'
}
