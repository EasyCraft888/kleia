/** The structured result of code.run (coderun.View), for the thread. */
export interface CodeRunView {
  code: string
  outcome: string
  output: string
  value: string
  error: string
}

const text = (value: unknown) => (typeof value === 'string' ? value : '')

/** The view of a result, or undefined when the data is not one. */
export function parseCodeRunView(data: unknown): CodeRunView | undefined {
  if (data === null || typeof data !== 'object') {
    return undefined
  }
  const record = data as Record<string, unknown>
  if (typeof record['code'] !== 'string') {
    return undefined
  }
  return {
    code: record['code'],
    outcome: text(record['outcome']),
    output: text(record['output']),
    value: text(record['value']),
    error: text(record['error']),
  }
}
