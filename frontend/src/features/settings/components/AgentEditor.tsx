import { Sparkles } from 'lucide-react'
import { useId, useState, type SyntheticEvent } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Checkbox } from '@/shared/ui/checkbox'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import type { AgentProfileView, AgentView, ToolView } from '../api/settings'
import { AgentDraftDialog } from './AgentDraftDialog'

/** The value of "The conversation's model" in the picker: Radix refuses an empty value. */
const CONVERSATION = 'conversation'

export interface AgentEditorProps {
  /** The agent edited; undefined: a new one. */
  agent?: AgentView
  /** The tools a sub-agent may get, with their description. */
  tools: readonly ToolView[]
  /** The models offered, "provider/model". */
  models: readonly string[]
  /** Saves; resolves to the refusal, undefined once saved. */
  onSave: (profile: AgentProfileView) => Promise<unknown>
  onClose: () => void
  /** Drafts a new agent from its description (E39-4): "Write with help" is offered only with it. */
  onDraft?: (description: string) => Promise<AgentProfileView>
}

/** The editor of one of the user's agents (E39-3): what it saves is checked again by the backend. */
export function AgentEditor({ agent, tools, models, onSave, onClose, onDraft }: AgentEditorProps) {
  const { t } = useTranslation()
  const id = useId()
  const [name, setName] = useState(agent?.name ?? '')
  const [description, setDescription] = useState(agent?.description ?? '')
  const [chosen, setChosen] = useState<readonly string[]>(agent?.tools ?? [])
  const [model, setModel] = useState(agent?.model ?? '')
  const [prompt, setPrompt] = useState(agent?.prompt ?? '')
  const [refusal, setRefusal] = useState<unknown>(undefined)
  const [helping, setHelping] = useState(false)
  /** A draft fills the editor, unsaved. */
  const fill = (draft: AgentProfileView) => {
    setName(draft.name)
    setDescription(draft.description)
    setChosen(draft.tools ?? [])
    setModel(draft.model)
    setPrompt(draft.prompt)
    setRefusal(undefined)
  }
  // A tool of the agent no longer offered (its module turned off) stays visible, to be unticked.
  const offered = [
    ...tools,
    ...chosen.filter((n) => !tools.some((tool) => tool.name === n)).map((n) => ({ name: n, description: '' })),
  ]
  const modelIds = model === '' || models.includes(model) ? models : [model, ...models]

  const submit = async (event: SyntheticEvent) => {
    event.preventDefault()
    setRefusal(undefined)
    const error = await onSave({
      name: name.trim(),
      description: description.trim(),
      tools: offered.map((tool) => tool.name).filter((n) => chosen.includes(n)),
      model,
      prompt: prompt.trim(),
    })
    if (error === undefined) {
      onClose()
    } else {
      setRefusal(error)
    }
  }

  return (
    <form
      noValidate
      className="flex flex-col gap-3 rounded-md border bg-card p-4"
      onSubmit={(event) => void submit(event)}
    >
      <div className="flex items-center gap-2">
        <h4 className="flex-1 text-[14px] font-semibold">
          {agent === undefined
            ? t('settings.subagents.editorNew')
            : t('settings.subagents.editorEdit', { name: agent.name })}
        </h4>
        {onDraft !== undefined && (
          <Button
            type="button"
            size="sm"
            onClick={() => {
              setHelping(true)
            }}
          >
            <Sparkles aria-hidden />
            {t('settings.subagents.writeWithHelp')}
          </Button>
        )}
      </div>
      {onDraft !== undefined && (
        <AgentDraftDialog
          open={helping}
          onDraft={onDraft}
          onDrafted={fill}
          onClose={() => {
            setHelping(false)
          }}
        />
      )}
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-name`}>{t('settings.subagents.name')}</Label>
        <Input
          id={`${id}-name`}
          className="font-mono"
          value={name}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-description`}>{t('settings.subagents.agentDescription')}</Label>
        <Input
          id={`${id}-description`}
          value={description}
          onChange={(e) => {
            setDescription(e.target.value)
          }}
        />
      </div>
      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1.5 text-[13px] font-medium">{t('settings.subagents.tools')}</legend>
        {offered.map((tool) => {
          const boxId = `${id}-tool-${tool.name}`
          return (
            <div key={tool.name} className="flex items-start gap-2">
              <Checkbox
                id={boxId}
                aria-describedby={tool.description === '' ? undefined : `${boxId}-description`}
                checked={chosen.includes(tool.name)}
                onCheckedChange={(on) => {
                  setChosen((c) => (on === true ? [...c, tool.name] : c.filter((n) => n !== tool.name)))
                }}
              />
              <div className="flex flex-col">
                <Label htmlFor={boxId} className="font-mono text-[12px]">
                  {tool.name}
                </Label>
                {tool.description !== '' && (
                  <span id={`${boxId}-description`} className="text-[12px] text-muted-foreground">
                    {tool.description}
                  </span>
                )}
              </div>
            </div>
          )
        })}
      </fieldset>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-model`}>{t('settings.subagents.model')}</Label>
        <Select
          value={model === '' ? CONVERSATION : model}
          onValueChange={(v) => {
            setModel(v === CONVERSATION ? '' : v)
          }}
        >
          <SelectTrigger id={`${id}-model`} className="w-72" aria-label={t('settings.subagents.model')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={CONVERSATION}>{t('settings.subagents.conversationModel')}</SelectItem>
            {modelIds.map((m) => (
              <SelectItem key={m} value={m}>
                {m}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-prompt`}>{t('settings.subagents.prompt')}</Label>
        <Textarea
          id={`${id}-prompt`}
          rows={6}
          value={prompt}
          onChange={(e) => {
            setPrompt(e.target.value)
          }}
        />
      </div>
      {refusal !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={refusal} />
        </p>
      )}
      <div className="flex gap-2">
        <Button type="submit" variant="primary">
          {t('settings.subagents.saveAgent')}
        </Button>
        <Button type="button" onClick={onClose}>
          {t('settings.subagents.cancel')}
        </Button>
      </div>
    </form>
  )
}
