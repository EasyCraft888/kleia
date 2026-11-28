import { useCallback, useId, useState, type ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'
import { conversationSettings, setInstructions } from '../api/conversationPanel'
import { useLoaded } from '../model/useLoaded'
import { Failure } from './Failure'

export interface SettingsTabProps {
  conversationId: string
  /** The model picker of the conversation, given by the shell. */
  modelPicker?: ReactNode
  /** The project of the conversation, given by the shell (E30-9). */
  projectField?: ReactNode
}

/**
 * The project of the conversation, its model and its own instructions, saved with the
 * Save button; they apply from the next message (E26-5).
 */
export function SettingsTab({ conversationId, modelPicker, projectField }: SettingsTabProps) {
  const { t } = useTranslation()
  const id = useId()
  const load = useCallback(() => conversationSettings(conversationId), [conversationId])
  const { data, error, setError, reload } = useLoaded(load)
  // The text being edited; undefined until the user types.
  const [draft, setDraft] = useState<string | undefined>(undefined)
  const [saved, setSaved] = useState(false)
  const stored = data?.instructions ?? ''
  const changed = draft !== undefined && draft !== stored

  const save = () => {
    if (draft === undefined) {
      return
    }
    setInstructions(conversationId, draft)
      .then(() => {
        setSaved(true)
        reload()
      })
      .catch(setError)
  }
  return (
    <div className="flex flex-col gap-5">
      {projectField}
      {modelPicker !== undefined && (
        <section className="flex flex-col gap-1.5">
          <h3 className="text-[13px] font-semibold">{t('conversationPanel.settings.model')}</h3>
          <div className="flex items-center gap-2">{modelPicker}</div>
        </section>
      )}
      <section className="flex flex-col gap-1.5">
        <label htmlFor={id} className="text-[13px] font-semibold">
          {t('conversationPanel.settings.instructions')}
        </label>
        <Textarea
          id={id}
          className="min-h-24 rounded-md border"
          disabled={data === undefined}
          value={draft ?? stored}
          onChange={(e) => {
            setDraft(e.target.value)
            setSaved(false)
          }}
        />
        <p className="text-[12px] text-muted-foreground">{t('conversationPanel.settings.instructionsHint')}</p>
        <div className="flex items-center gap-2">
          <Button variant="primary" size="sm" disabled={!changed} onClick={save}>
            {t('conversationPanel.settings.save')}
          </Button>
          {saved && (
            <span role="status" className="text-[12px] text-muted-foreground">
              {t('conversationPanel.settings.saved')}
            </span>
          )}
        </div>
      </section>
      <Failure error={error} />
    </div>
  )
}
