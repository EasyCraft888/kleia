import { TriangleAlert } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { providerName } from '@/shared/lib/providers'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'
import {
  offeredModels,
  setProjectInstructions,
  setProjectModel,
  type OfferedModel,
} from '../../api/projects_instructions'
import type { ProjectSectionProps } from '../sections'

/** The value of a model in the picker; "" for the default model. */
function key(provider: string, model: string): string {
  return provider === '' && model === '' ? '' : `${provider}/${model}`
}

/**
 * The instructions added to the prompt of every conversation of the project,
 * saved with the Save button, and the model its new conversations start on
 * (E30-6).
 */
export function InstructionsSection({ project, onChanged }: ProjectSectionProps) {
  const { t } = useTranslation()
  const titleId = useId()
  const textId = useId()
  const modelId = useId()
  const [models, setModels] = useState<OfferedModel[] | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  // The text being edited; undefined until the user types.
  const [draft, setDraft] = useState<string | undefined>(undefined)
  const [saved, setSaved] = useState(false)
  useEffect(() => {
    let active = true
    offeredModels()
      .then((list) => {
        if (active) {
          setModels(list)
        }
      })
      .catch((failure: unknown) => {
        if (active) {
          setError(failure)
        }
      })
    return () => {
      active = false
    }
  }, [])
  const changed = draft !== undefined && draft !== project.instructions
  const save = () => {
    if (draft === undefined) {
      return
    }
    setProjectInstructions(project.id, draft)
      .then(() => {
        setError(undefined)
        setSaved(true)
        onChanged()
      })
      .catch(setError)
  }
  const choose = (value: string) => {
    const chosen = models?.find((m) => key(m.provider, m.model) === value)
    setProjectModel(project.id, chosen?.provider ?? '', chosen?.model ?? '')
      .then(() => {
        setError(undefined)
        onChanged()
      })
      .catch(setError)
  }
  const current = key(project.provider, project.model)
  const missing = models !== undefined && current !== '' && !models.some((m) => key(m.provider, m.model) === current)
  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-3">
      <h2 id={titleId} className="text-sm font-semibold">
        {t('projects.instructions.title')}
      </h2>
      <div className="flex flex-col gap-1.5">
        <label htmlFor={textId} className="text-[13px] font-medium">
          {t('projects.instructions.label')}
        </label>
        <Textarea
          id={textId}
          className="min-h-24 rounded-md border"
          value={draft ?? project.instructions}
          onChange={(e) => {
            setDraft(e.target.value)
            setSaved(false)
          }}
        />
        <p className="text-[12px] text-muted-foreground">{t('projects.instructions.hint')}</p>
        <div className="flex items-center gap-2">
          <Button variant="primary" size="sm" disabled={!changed} onClick={save}>
            {t('projects.instructions.save')}
          </Button>
          {saved && (
            <span role="status" className="text-[12px] text-muted-foreground">
              {t('projects.instructions.saved')}
            </span>
          )}
        </div>
      </div>
      {missing && (
        <p
          role="status"
          className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-[13px] text-brand-800"
        >
          <TriangleAlert aria-hidden className="mt-0.5 size-4 flex-none" />
          {t('projects.instructions.modelMissing')}
        </p>
      )}
      {models !== undefined && (
        <div className="flex flex-col gap-1.5">
          <label htmlFor={modelId} className="text-[13px] font-medium">
            {t('projects.instructions.model')}
          </label>
          <select
            id={modelId}
            className="h-8 max-w-sm rounded-md border bg-background px-2 text-[13px]"
            value={missing ? '' : current}
            onChange={(e) => {
              choose(e.target.value)
            }}
          >
            <option value="">{t('projects.instructions.defaultModel')}</option>
            {models.map((m) => (
              <option key={key(m.provider, m.model)} value={key(m.provider, m.model)}>
                {t('projects.instructions.modelOption', { model: m.model, provider: providerName(m.provider) })}
              </option>
            ))}
          </select>
          <p className="text-[12px] text-muted-foreground">{t('projects.instructions.modelHint')}</p>
        </div>
      )}
      {error !== undefined && (
        <p className="text-[13px] text-destructive">
          <ErrorMessage error={error} />
        </p>
      )}
    </section>
  )
}
