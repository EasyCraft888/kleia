/** The structured result of code.run (coderun.View), for the thread. */
export interface CodeRunView {
  code: string
  outcome: string
  output: string
  value: string
  error: string
  /** The paths of the files read, as the call gave them. */
  inputs: string[]
  /** The files produced, by name and size in bytes. */
  outputs: CodeRunFile[]
}

/** A file a run produced, as the block shows it. */
export interface CodeRunFile {
  name: string
  size: number
}

const text = (value: unknown) => (typeof value === 'string' ? value : '')

const paths = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : []

const isFile = (value: unknown): value is CodeRunFile =>
  value !== null &&
  typeof value === 'object' &&
  typeof (value as Record<string, unknown>)['name'] === 'string' &&
  typeof (value as Record<string, unknown>)['size'] === 'number'

const files = (value: unknown): CodeRunFile[] =>
  Array.isArray(value) ? value.filter(isFile).map(({ name, size }) => ({ name, size })) : []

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
    inputs: paths(record['inputs']),
    outputs: files(record['outputs']),
  }
}
