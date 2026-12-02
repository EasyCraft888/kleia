import { Sparkles } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'

export interface CommandViewProps {
  /** What the backend prepared: the command or the script as it will run. */
  details: Readonly<Record<string, string | undefined>>
  /** A model's summary of the command (ADR 0070), empty when there is none. */
  summary?: string
  /** The summary is being written. */
  explaining?: boolean
}

/**
 * A command the assistant wants to run: a model's summary of it when there
 * is one, then the exact command line, never editable.
 */
export function CommandView({ details, summary = '', explaining = false }: CommandViewProps) {
  const { t } = useTranslation()
  const command = details['command'] ?? ''
  return (
    <section className="flex flex-col gap-2" aria-label={t('validation.command.title')}>
      <Summary summary={summary} explaining={explaining} />
      <pre className="m-0 max-h-72 overflow-auto rounded-md border bg-background p-3 font-mono text-[12px] whitespace-pre-wrap break-all">
        {command}
      </pre>
    </section>
  )
}

/** The model's summary, or that it is being written; nothing otherwise. */
function Summary({ summary, explaining }: { summary: string; explaining: boolean }) {
  const { t } = useTranslation()
  if (summary === '' && !explaining) {
    return null
  }
  return (
    <section
      className="flex gap-2 rounded-md border bg-muted/40 p-3 text-[13px]"
      aria-label={t('validation.command.summary')}
      aria-busy={summary === ''}
    >
      <Sparkles className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
      {summary === '' ? (
        <p className="m-0 text-muted-foreground" role="status">
          {t('validation.command.summaryLoading')}
        </p>
      ) : (
        <div className="flex flex-col gap-1">
          <p className="m-0">{summary}</p>
          <p className="m-0 text-[12px] text-muted-foreground">{t('validation.command.summaryDisclaimer')}</p>
        </div>
      )}
    </section>
  )
}
