import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Switch } from '@/shared/ui/switch'
import type { ContaminationView } from '../api/settings'

/** The sources, in the order of the backend (ports.TaintSources). */
const SOURCES = [
  'web_search',
  'web_page',
  'mcp',
  'plugin',
  'email',
  'calendar',
  'contacts',
  'knowledge',
  'downloaded_file',
  'imported_skill',
  'cli',
] as const

export interface ContaminationSectionProps {
  contamination: ContaminationView
  onSave: (v: ContaminationView) => Promise<boolean>
}

/**
 * What taints a conversation (ADR 0048): one switch per source, the tools
 * that never taint, and whether a tainted conversation still offers to
 * approve a tool for the session.
 */
export function ContaminationSection({ contamination, onSave }: ContaminationSectionProps) {
  const { t } = useTranslation()
  const [pattern, setPattern] = useState('')
  const sources = contamination.sources ?? {}
  const exceptions = contamination.exceptions ?? []
  const save = (change: Partial<ContaminationView>) => onSave({ ...contamination, sources, exceptions, ...change })

  return (
    <div className="flex max-w-lg flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.contamination.description')}</p>

      <section className="flex flex-col gap-3" aria-labelledby="settings-contamination-sources">
        <h3 id="settings-contamination-sources" className="font-semibold">
          {t('settings.contamination.sources')}
        </h3>
        {SOURCES.map((name) => (
          <div key={name} className="flex items-start gap-3">
            <div className="flex-1">
              <Label htmlFor={`settings-contamination-${name}`}>{t(`settings.contamination.source.${name}`)}</Label>
              <p id={`settings-contamination-${name}-hint`} className="text-[12px] text-muted-foreground">
                {t(`settings.contamination.source.${name}Hint`)}
              </p>
            </div>
            <Switch
              id={`settings-contamination-${name}`}
              aria-describedby={`settings-contamination-${name}-hint`}
              checked={sources[name] !== false}
              onCheckedChange={(on) => {
                void save({ sources: { ...sources, [name]: on } })
              }}
            />
          </div>
        ))}
      </section>

      <section className="flex flex-col gap-3" aria-labelledby="settings-contamination-exceptions">
        <h3 id="settings-contamination-exceptions" className="font-semibold">
          {t('settings.contamination.exceptions')}
        </h3>
        <p className="text-[12px] text-muted-foreground">{t('settings.contamination.exceptionsHint')}</p>
        {exceptions.length > 0 && (
          <ul className="flex flex-col gap-1">
            {exceptions.map((e) => (
              <li key={e} className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5">
                <code className="flex-1 font-mono text-[12px]">{e}</code>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('settings.contamination.removeException', { pattern: e })}
                  onClick={() => {
                    void save({ exceptions: exceptions.filter((x) => x !== e) })
                  }}
                >
                  <Trash2 aria-hidden className="size-3.5" />
                </Button>
              </li>
            ))}
          </ul>
        )}
        <form
          className="flex items-center gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            void save({ exceptions: [...exceptions, pattern.trim()] }).then((ok) => {
              if (ok) {
                setPattern('')
              }
            })
          }}
        >
          <Input
            aria-label={t('settings.contamination.pattern')}
            placeholder={t('settings.contamination.patternPlaceholder')}
            className="max-w-xs font-mono"
            value={pattern}
            onChange={(e) => {
              setPattern(e.target.value)
            }}
          />
          <Button type="submit" disabled={pattern.trim() === ''}>
            <Plus aria-hidden className="size-4" />
            {t('settings.contamination.addException')}
          </Button>
        </form>
      </section>

      <div className="flex items-start gap-3">
        <div className="flex-1">
          <Label htmlFor="settings-contamination-session">{t('settings.contamination.sessionApproval')}</Label>
          <p id="settings-contamination-session-hint" className="text-[12px] text-muted-foreground">
            {t('settings.contamination.sessionApprovalHint')}
          </p>
        </div>
        <Switch
          id="settings-contamination-session"
          aria-describedby="settings-contamination-session-hint"
          checked={contamination.sessionApproval}
          onCheckedChange={(on) => {
            void save({ sessionApproval: on })
          }}
        />
      </div>
    </div>
  )
}
