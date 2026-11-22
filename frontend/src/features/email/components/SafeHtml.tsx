import { useMemo } from 'react'
import { useTranslation } from '@/shared/i18n'
import { sanitizeEmailHtml } from '../model/sanitize'
import { buildSrcdoc } from '../model/srcdoc'

/**
 * Untrusted email HTML (ADR 0015): sanitized, then shown in a frame whose
 * sandbox is empty — no script, no form, no navigation, no same origin —
 * and whose document loads nothing remote.
 */
export function SafeHtml({ html }: { html: string }) {
  const { t } = useTranslation()
  const srcdoc = useMemo(() => buildSrcdoc(sanitizeEmailHtml(html)), [html])
  return (
    <iframe
      title={t('email.frameTitle')}
      sandbox=""
      srcDoc={srcdoc}
      referrerPolicy="no-referrer"
      className="min-h-[360px] w-full flex-1 rounded-md border border-border bg-white"
    />
  )
}
