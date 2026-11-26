import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import type { AgentProfileView, SubAgentsView } from '../api/settings'
import { AgentsList } from './AgentsList'

/** Smallest and largest number of sub-agents at once (ports.MaxSubAgentsParallel); the backend checks it again. */
const MIN = 1
const MAX = 8

export interface SubAgentsSectionProps {
  subAgents: SubAgentsView
  onSave: (v: SubAgentsView) => Promise<boolean>
  /** Turns an agent of the catalog on or off at once (E39-2). */
  onToggleAgent: (name: string, enabled: boolean) => Promise<boolean>
  /** The models offered, "provider/model", for the user's agents (E39-3). */
  models?: readonly string[]
  /** Saves one of the user's agents (undefined name: a new one); resolves to the refusal. */
  onSaveAgent?: (name: string | undefined, profile: AgentProfileView) => Promise<unknown>
  /** Deletes one of the user's agents. */
  onDeleteAgent?: (name: string) => Promise<boolean>
  /** Drafts a new agent from its description, with a model's help (E39-4); rejects with the coded refusal. */
  onDraftAgent?: (description: string) => Promise<AgentProfileView>
}

/**
 * How many sub-agents work at once in a conversation (E37-3), the
 * catalog's agents with their switch (E39-2) and the user's own agents
 * (E39-3).
 */
export function SubAgentsSection({
  subAgents,
  onSave,
  onToggleAgent,
  models,
  onSaveAgent,
  onDeleteAgent,
  onDraftAgent,
}: SubAgentsSectionProps) {
  const { t } = useTranslation()
  const [value, setValue] = useState(String(subAgents.maxParallel))
  return (
    <div className="flex flex-col gap-6">
      {/* The backend checks the range and says why it refuses: no browser bubble. */}
      <form
        noValidate
        className="flex max-w-md flex-col gap-3"
        onSubmit={(event) => {
          event.preventDefault()
          void onSave({ maxParallel: Math.trunc(Number(value)) })
        }}
      >
        <p className="text-muted-foreground">{t('settings.subagents.description')}</p>
        <div className="flex w-40 flex-col gap-1.5">
          <Label htmlFor="settings-subagents">{t('settings.subagents.maxParallel')}</Label>
          <Input
            id="settings-subagents"
            type="number"
            min={MIN}
            max={MAX}
            step={1}
            value={value}
            onChange={(e) => {
              setValue(e.target.value)
            }}
          />
        </div>
        <Button type="submit" variant="primary" className="self-start">
          {t('settings.subagents.save')}
        </Button>
      </form>
      <AgentsList
        agents={subAgents.agents ?? []}
        onToggle={onToggleAgent}
        tools={subAgents.tools ?? []}
        {...(models === undefined ? {} : { models })}
        {...(onSaveAgent === undefined ? {} : { onSaveAgent })}
        {...(onDeleteAgent === undefined ? {} : { onDeleteAgent })}
        {...(onDraftAgent === undefined ? {} : { onDraftAgent })}
      />
    </div>
  )
}
