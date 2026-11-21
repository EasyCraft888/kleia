/** Context shared by the widgets and templates of a SchemaForm. */
export interface SchemaFormContext {
  /** Secret fields (JSON pointers) and whether a value is stored. */
  secrets: Record<string, boolean>
  /** Label of a field: a locale key for a built-in module, else as given. */
  label: (name: string, fallback: string) => string
}

/** JSON pointer of a field from its RJSF path. */
export function pointer(path: readonly (string | number)[]): string {
  return path.length === 0 ? '' : `/${path.map(String).join('/')}`
}
