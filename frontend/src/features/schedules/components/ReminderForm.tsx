import { useState, type SyntheticEvent } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import type { Outcome } from '../model/useSchedules'

type Mode = 'once' | 'repeat'

export interface ReminderFormProps {
  /** Creates a one-shot reminder at the local time as typed. */
  onAddAt: (text: string, at: string) => Promise<Outcome>
  /** Creates a repeating reminder on the cron expression as typed. */
  onAddCron: (text: string, cron: string) => Promise<Outcome>
  /** Opens the user guide on the schedules page, when the shell offers it. */
  onOpenGuide?: (() => void) | undefined
}

/**
 * Creates a reminder (only: an agent schedule comes from a conversation):
 * a text, once at a local date and time or repeating on a cron expression.
 * What the user typed is sent as it is; Kleia checks it, and a refusal is
 * shown in the form.
 */
export function ReminderForm({ onAddAt, onAddCron, onOpenGuide }: ReminderFormProps) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const [mode, setMode] = useState<Mode>('once')
  const [at, setAt] = useState('')
  const [cron, setCron] = useState('')
  const [error, setError] = useState<unknown>(undefined)
  const submit = (e: SyntheticEvent) => {
    e.preventDefault()
    if (text.trim() === '') {
      return
    }
    setError(undefined)
    void (mode === 'once' ? onAddAt(text, at) : onAddCron(text, cron)).then((outcome) => {
      if (outcome.ok) {
        setText('')
        setAt('')
        setCron('')
      } else {
        setError(outcome.error)
      }
    })
  }
  return (
    <form onSubmit={submit} className="flex flex-col gap-2 border-b px-3 py-2.5">
      <Input
        aria-label={t('schedules.form.text')}
        placeholder={t('schedules.form.textPlaceholder')}
        value={text}
        onChange={(e) => {
          setText(e.target.value)
        }}
      />
      <ToggleGroup
        type="single"
        aria-label={t('schedules.form.mode')}
        className="self-start"
        value={mode}
        onValueChange={(v) => {
          if (v === 'once' || v === 'repeat') {
            setMode(v)
          }
        }}
      >
        <ToggleGroupItem value="once">{t('schedules.form.once')}</ToggleGroupItem>
        <ToggleGroupItem value="repeat">{t('schedules.form.repeat')}</ToggleGroupItem>
      </ToggleGroup>
      {mode === 'once' ? (
        <Input
          type="datetime-local"
          aria-label={t('schedules.form.at')}
          className="w-auto"
          value={at}
          onChange={(e) => {
            setAt(e.target.value)
          }}
        />
      ) : (
        <div className="flex flex-col gap-1">
          <Input
            aria-label={t('schedules.form.cron')}
            placeholder={t('schedules.form.cronPlaceholder')}
            className="font-mono"
            value={cron}
            onChange={(e) => {
              setCron(e.target.value)
            }}
          />
          <p className="text-[12px] text-muted-foreground">
            {t('schedules.form.cronHint')}
            {onOpenGuide !== undefined && (
              <>
                {' '}
                <Button type="button" variant="link" className="h-auto p-0 text-[12px]" onClick={onOpenGuide}>
                  {t('schedules.form.guide')}
                </Button>
              </>
            )}
          </p>
        </div>
      )}
      {error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      <Button type="submit" variant="primary" className="self-end" disabled={text.trim() === ''}>
        {t('schedules.form.add')}
      </Button>
    </form>
  )
}
