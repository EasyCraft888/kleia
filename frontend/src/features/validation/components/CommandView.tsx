import { Sparkles } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { revealHidden } from '../model/invisible'

/** Details of a command shown beside it, in this order, when present. */
const ROWS = ['folder', 'effect', 'method', 'path', 'sandbox', 'network'] as const

const EFFECTS = ['read', 'write', 'destructive'] as const
type Effect = (typeof EFFECTS)[number]

function isEffect(value: string): value is Effect {
  return (EFFECTS as readonly string[]).includes(value)
}

export interface CommandViewProps {
  /** What the backend prepared (ADR 0099): the command line as it will run, its folder… */
  details: Readonly<Record<string, string | undefined>>
  /** A model's summary of the command (ADR 0070), empty when there is none. */
  summary?: string
  /** The summary is being written. */
  explaining?: boolean
}

/**
 * A program the assistant wants to run: a model's summary of it when there
 * is one, the exact command line, never editable, then its folder and its
 * effect (and the method and path of an API call), or, for a script, its
 * folder, its sandbox and its network. A character that would not show as
 * itself (a bidi control, a zero-width character) is written as its code
 * point, so what shows is what runs.
 */
export function CommandView({ details, summary = '', explaining = false }: CommandViewProps) {
  const { t } = useTranslation()
  const command = details['command'] ?? ''
  return (
    <section className="flex flex-col gap-2" aria-label={t('validation.command.title')}>
      <Summary summary={summary} explaining={explaining} />
      <pre className="m-0 max-h-72 overflow-auto rounded-md border bg-background p-3 font-mono text-[12px] whitespace-pre-wrap break-all">
        <Shown text={command} />
      </pre>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1 text-[13px]">
        {ROWS.filter((key) => (details[key] ?? '') !== '').map((key) => {
          const value = details[key] ?? ''
          return (
            <div key={key} className="contents">
              <dt className="text-muted-foreground">{t(`validation.command.${key}`)}</dt>
              <dd className="m-0 min-w-0 break-all font-mono text-[12px]">
                {key === 'effect' && isEffect(value) ? (
                  <span className="font-sans text-[13px]">{t(`validation.command.effects.${value}`)}</span>
                ) : key === 'network' && (value === 'on' || value === 'off') ? (
                  <span className="font-sans text-[13px]">{t(`validation.command.networks.${value}`)}</span>
                ) : key === 'sandbox' && value === 'none' ? (
                  <span className="font-sans text-[13px] text-primary">{t('validation.command.noSandbox')}</span>
                ) : (
                  <Shown text={value} />
                )}
              </dd>
            </div>
          )
        })}
      </dl>
    </section>
  )
}

/** Text with every character that would not show written as its code point, marked. */
function Shown({ text }: { text: string }) {
  return (
    <>
      {revealHidden(text).map((part, index) =>
        part.escaped ? (
          <mark key={index} className="rounded-sm bg-destructive/15 px-0.5 text-destructive">
            {part.text}
          </mark>
        ) : (
          part.text
        ),
      )}
    </>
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
