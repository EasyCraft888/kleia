import type { ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatBytes } from '@/shared/lib/format'
import { parseCodeRunView } from '../model/view'

function Section({ title, children, tone }: { title: string; children: string; tone?: 'error' }) {
  return (
    <section aria-label={title} className="border-t px-2.5 py-2">
      <h4 className="mb-1 font-sans text-[11px] font-semibold text-muted-foreground uppercase">{title}</h4>
      <pre
        className={cn(
          'max-h-72 overflow-auto font-mono text-[12px] whitespace-pre-wrap',
          tone === 'error' && 'text-destructive',
        )}
      >
        {children}
      </pre>
    </section>
  )
}

function FileSection({ title, lines, note }: { title: string; lines: string[]; note?: string }) {
  return (
    <section aria-label={title} className="border-t px-2.5 py-2">
      <h4 className="mb-1 font-sans text-[11px] font-semibold text-muted-foreground uppercase">{title}</h4>
      <ul className="font-mono text-[12px] break-all">
        {lines.map((line, index) => (
          <li key={index}>{line}</li>
        ))}
      </ul>
      {note !== undefined && <p className="mt-1 font-sans text-[12px] text-muted-foreground">{note}</p>}
    </section>
  )
}

/**
 * A code.run block in the thread (F11-3): the code the model wrote, then
 * what it printed, its result and its error, then the files it read and
 * produced (F11-5): paths, names and sizes, never their content.
 */
export function CodeRunResult({ data }: { data: unknown }): ReactNode {
  const { t, i18n } = useTranslation()
  const view = parseCodeRunView(data)
  if (view === undefined) {
    return null
  }
  const nothing = view.output === '' && view.value === '' && view.error === ''
  return (
    <div className="rounded-md border bg-muted/30">
      <Section title={t('codeRun.code')}>{view.code}</Section>
      {view.output !== '' && <Section title={t('codeRun.output')}>{view.output}</Section>}
      {view.value !== '' && <Section title={t('codeRun.value')}>{view.value}</Section>}
      {view.error !== '' && (
        <Section title={t('codeRun.error')} tone="error">
          {view.error}
        </Section>
      )}
      {view.inputs.length > 0 && <FileSection title={t('codeRun.inputs')} lines={view.inputs} />}
      {view.outputs.length > 0 && (
        <FileSection
          title={t('codeRun.outputs')}
          lines={view.outputs.map((file) => `${file.name} · ${formatBytes(file.size, i18n.language)}`)}
          note={t('codeRun.kept')}
        />
      )}
      {nothing && (
        <p className="border-t px-2.5 py-2 font-sans text-[12px] text-muted-foreground">{t('codeRun.nothing')}</p>
      )}
    </div>
  )
}

/** The thread's view of code.run results, registered by the shell. */
export function codeResultViews() {
  return {
    'code.run': (data: unknown) => <CodeRunResult data={data} />,
  }
}
