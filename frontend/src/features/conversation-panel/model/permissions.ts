import type { ConversationToolView } from '../api/conversationPanel'

/** A module's tools, in the order the backend listed them. */
export interface ModuleTools {
  module: string
  tools: ConversationToolView[]
}

/** Groups the tools by module, modules sorted, the general ones ("") last. */
export function byModule(tools: readonly ConversationToolView[]): ModuleTools[] {
  const groups = new Map<string, ConversationToolView[]>()
  for (const tool of tools) {
    const list = groups.get(tool.module) ?? []
    list.push(tool)
    groups.set(tool.module, list)
  }
  return [...groups.entries()]
    .sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)))
    .map(([module, list]) => ({ module, tools: list }))
}

/** Locale key of the plain-language action of a tool, as in Settings › Permissions. */
export function actionKey(tool: string): string {
  return `settings.permissions.actions.${tool.replaceAll('.', '_')}`
}
