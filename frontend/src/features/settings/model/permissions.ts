export type Group = 'tasks' | 'email' | 'files' | 'plugins' | 'other'

export const GROUPS: readonly Group[] = ['tasks', 'email', 'files', 'plugins', 'other']

/** Group of a pattern in the permissions table. */
export function groupOf(pattern: string): Group {
  if (pattern.includes('→') || pattern.startsWith('plugin')) {
    return 'plugins'
  }
  const prefix = pattern.split(/[.\s]/, 1)[0] ?? ''
  switch (prefix) {
    case 'tasks':
    case 'notes':
      return 'tasks'
    case 'email':
      return 'email'
    case 'files':
      return 'files'
    default:
      return 'other'
  }
}

/** Locale key of the plain-language action of a pattern ("tasks.*" → tasks_all). */
export function actionKey(pattern: string): string {
  return `settings.permissions.actions.${pattern.replace('.*', '_all').replace('*', 'all').replaceAll('.', '_')}`
}
