import { useId, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Switch } from '@/shared/ui/switch'
import type { AgentView } from '../api/settings'

export interface AgentsListProps {
  agents: readonly AgentView[]
  /** Saves the switch at once; false: refused (the error is shown by the caller). */
  onToggle: (name: string, enabled: boolean) => Promise<boolean>
}

/** The catalog's agents, each with its enable switch (E39-2): a refused switch goes back. */
export function AgentsList({ agents, onToggle }: AgentsListProps) {
  const { t } = useTranslation()
  const titleId = useId()
  // What the user switched, until the backend's view says the same.
  const [switched, setSwitched] = useState<Record<string, boolean>>({})
  if (agents.length === 0) {
    return null
  }
  const toggle = async (name: string, before: boolean, enabled: boolean) => {
    setSwitched((s) => ({ ...s, [name]: enabled }))
    if (!(await onToggle(name, enabled))) {
      setSwitched((s) => ({ ...s, [name]: before }))
    }
  }
  return (
    <section className="flex max-w-lg flex-col gap-2 border-t pt-4">
      <h3 id={titleId} className="text-[15px] font-semibold">
        {t('settings.subagents.agents')}
      </h3>
      <p className="text-[12px] text-muted-foreground">{t('settings.subagents.agentsDescription')}</p>
      <ul aria-labelledby={titleId} className="flex flex-col gap-1">
        {agents.map((agent) => {
          const on = switched[agent.name] ?? agent.enabled
          return (
            <li key={agent.name} className="flex items-start gap-3 rounded-md border bg-card px-3 py-2">
              <div className="flex flex-1 flex-col gap-0.5">
                <div className="flex items-center gap-2">
                  <span className="font-mono text-[12px]">{agent.name}</span>
                  {agent.standard && <Badge variant="outline">{t('settings.subagents.standard')}</Badge>}
                </div>
                <p className="text-[12px] text-muted-foreground">{agent.description}</p>
              </div>
              <Switch
                aria-label={t('settings.subagents.enable', { name: agent.name })}
                checked={on}
                onCheckedChange={(enabled) => {
                  void toggle(agent.name, on, enabled)
                }}
              />
            </li>
          )
        })}
      </ul>
    </section>
  )
}
