import { ShieldAlert } from 'lucide-react'
import { Trans, useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'

export interface EscalationViewProps {
  /** Kleia's reasons for confirming this call one by one, as codes (ADR 0088). */
  escalations: readonly string[]
  /** What the tool found, e.g. the script of a page, or the file edited outside Kleia. */
  details: Readonly<Record<string, string | undefined>>
}

/**
 * Why Kleia asks for this call each time, in its own words: fixed
 * statements translated from codes, never a model's summary (ADR 0088),
 * then the file it concerns and the script found, when there are.
 */
export function EscalationView({ escalations, details }: EscalationViewProps) {
  const { t, i18n } = useTranslation()
  const statement = (code: string) => {
    const key = `validation.escalation.${code}`
    return i18n.exists(key) ? (t as unknown as (k: string) => string)(key) : t('validation.escalation.unknown')
  }
  const script = details['script'] ?? ''
  const file = details['file'] ?? ''
  return (
    <Alert variant="taint" className="rounded-md border">
      <ShieldAlert aria-hidden />
      <AlertDescription className="flex flex-col gap-1">
        {escalations.map((code) => (
          <p key={code} className="m-0">
            {statement(code)}
          </p>
        ))}
        {file !== '' && (
          <p className="m-0">
            <Trans
              i18nKey="validation.escalation.file"
              values={{ file }}
              components={{ code: <code className="font-mono" /> }}
            />
          </p>
        )}
        {script !== '' && (
          <p className="m-0">
            <Trans
              i18nKey="validation.escalation.script"
              values={{ script }}
              components={{ code: <code className="font-mono" /> }}
            />
          </p>
        )}
      </AlertDescription>
    </Alert>
  )
}
