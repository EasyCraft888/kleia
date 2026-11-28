import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { Switch } from '@/shared/ui/switch'
import type { AgentProfileView, AgentView, ToolView } from '../api/settings'
import { AgentEditor } from './AgentEditor'

export interface AgentsListProps {
  agents: readonly AgentView[]
  /** Saves the switch at once; false: refused (the error is shown by the caller). */
  onToggle: (name: string, enabled: boolean) => Promise<boolean>
  /** The tools a user's agent may get (E39-3). */
  tools?: readonly ToolView[]
  /** The models offered, "provider/model". */
  models?: readonly string[]
  /** Saves one of the user's agents: name is the one edited, undefined for a new one; resolves to the refusal. */
  onSaveAgent?: (name: string | undefined, profile: AgentProfileView) => Promise<unknown>
  /** Deletes one of the user's agents, once confirmed. */
  onDeleteAgent?: (name: string) => Promise<boolean>
  /** Drafts a new agent from its description (E39-4); rejects with the coded refusal. */
  onDraftAgent?: (description: string) => Promise<AgentProfileView>
}

/** What the editor shows: a new agent, or one of the user's. */
type Editing = { kind: 'new' } | { kind: 'edit'; agent: AgentView }

/**
 * The catalog's agents, each with its enable switch (E39-2): a refused
 * switch goes back. The user's own agents follow, marked as theirs, with
 * Edit and Delete; a file in error shows its message (E39-3).
 */
export function AgentsList({
  agents,
  onToggle,
  tools = [],
  models = [],
  onSaveAgent,
  onDeleteAgent,
  onDraftAgent,
}: AgentsListProps) {
  const { t } = useTranslation()
  const titleId = useId()
  // What the user switched, until the backend's view says the same.
  const [switched, setSwitched] = useState<Record<string, boolean>>({})
  const [editing, setEditing] = useState<Editing | undefined>(undefined)
  const [deleting, setDeleting] = useState<string | undefined>(undefined)
  const toggle = async (name: string, before: boolean, enabled: boolean) => {
    setSwitched((s) => ({ ...s, [name]: enabled }))
    if (!(await onToggle(name, enabled))) {
      setSwitched((s) => ({ ...s, [name]: before }))
    }
  }
  const editable = onSaveAgent !== undefined
  return (
    <section className="flex max-w-lg flex-col gap-2 border-t pt-4">
      <div className="flex items-center gap-2">
        <h3 id={titleId} className="flex-1 text-[15px] font-semibold">
          {t('settings.subagents.agents')}
        </h3>
        {editable && (
          <Button
            size="sm"
            onClick={() => {
              setEditing({ kind: 'new' })
            }}
          >
            <Plus aria-hidden />
            {t('settings.subagents.newAgent')}
          </Button>
        )}
      </div>
      <p className="text-[12px] text-muted-foreground">{t('settings.subagents.agentsDescription')}</p>
      {editable && editing !== undefined && (
        <AgentEditor
          key={editing.kind === 'new' ? '' : editing.agent.name}
          {...(editing.kind === 'edit' ? { agent: editing.agent } : {})}
          {...(editing.kind === 'new' && onDraftAgent !== undefined ? { onDraft: onDraftAgent } : {})}
          tools={tools}
          models={models}
          onSave={(profile) => onSaveAgent(editing.kind === 'new' ? undefined : editing.agent.name, profile)}
          onClose={() => {
            setEditing(undefined)
          }}
        />
      )}
      {agents.length > 0 && (
        <ul aria-labelledby={titleId} className="flex flex-col gap-1">
          {agents.map((agent) => {
            const on = switched[agent.name] ?? agent.enabled
            return (
              <li
                key={`${String(agent.standard)}-${agent.name}`}
                className="flex items-start gap-3 rounded-md border bg-card px-3 py-2"
              >
                <div className="flex flex-1 flex-col gap-0.5">
                  <div className="flex items-center gap-2">
                    <span className="font-mono text-[12px]">{agent.name}</span>
                    <Badge variant="outline">
                      {agent.standard ? t('settings.subagents.standard') : t('settings.subagents.yours')}
                    </Badge>
                  </div>
                  {agent.error ? (
                    <p className="text-[12px] text-primary">
                      <ErrorMessage error={agent.error} />
                    </p>
                  ) : (
                    <p className="text-[12px] text-muted-foreground">{agent.description}</p>
                  )}
                </div>
                {!agent.standard && editable && (
                  <>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t('settings.subagents.edit', { name: agent.name })}
                      onClick={() => {
                        setEditing({ kind: 'edit', agent })
                      }}
                    >
                      <Pencil aria-hidden className="size-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t('settings.subagents.delete', { name: agent.name })}
                      onClick={() => {
                        setDeleting(agent.name)
                      }}
                    >
                      <Trash2 aria-hidden className="size-3.5" />
                    </Button>
                  </>
                )}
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
      )}
      <Dialog
        open={deleting !== undefined}
        onOpenChange={(open) => {
          if (!open) {
            setDeleting(undefined)
          }
        }}
      >
        <DialogContent role="alertdialog" className="gap-3 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.subagents.deleteQuestion', { name: deleting ?? '' })}</DialogTitle>
            <DialogDescription>{t('settings.subagents.deleteConsequence')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              onClick={() => {
                setDeleting(undefined)
              }}
            >
              {t('settings.subagents.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                const name = deleting
                setDeleting(undefined)
                if (name !== undefined) {
                  void onDeleteAgent?.(name)
                }
              }}
            >
              {t('settings.subagents.confirmDelete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}
