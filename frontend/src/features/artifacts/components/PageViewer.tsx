import { X } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { SandboxedPage } from '@/shared/sandbox'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { artifactViewSource } from '../model/card'
import { usePageRequests, type HostAnswer, type HostQuestion } from './usePageRequests'

export interface PageViewerProps {
  /** The page's file. */
  path: string
  name: string
  /** The page's view token; undefined: the viewer is closed. */
  token: string | undefined
  /** How many times Kleia rewrote the page: a new revision loads it again. */
  revision?: number
  onClose: () => void
}

/**
 * The viewer of a page (ADR 0088): a large dialog running the page in a
 * sandboxed frame Kleia serves with no network. The page reads data by
 * asking the viewer, which asks the user about each new domain, and lists
 * the domains the page may read from, by a rule of the user or this time,
 * each with its revoke.
 */
export function PageViewer({ path, name, token, revision = 0, onClose }: PageViewerProps) {
  const { t } = useTranslation()
  const { onRequest, question, answer, domains, revoke } = usePageRequests(path, revision, token !== undefined)
  return (
    <Dialog
      open={token !== undefined}
      onOpenChange={(open) => {
        if (!open) {
          onClose()
        }
      }}
    >
      <DialogContent closeLabel={t('artifacts.close')} className="h-[85vh] gap-3 p-4 sm:max-w-5xl">
        <DialogHeader className="pr-10">
          <DialogTitle className="truncate">{name}</DialogTitle>
          <DialogDescription className="sr-only">{t('artifacts.viewer', { name })}</DialogDescription>
        </DialogHeader>
        {question !== undefined && <HostPrompt question={question} onAnswer={answer} />}
        {domains.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 text-[12px] text-muted-foreground">
            <span>{t('artifacts.domains.label')}</span>
            {domains.map(({ domain, scope }) => (
              <span
                key={domain}
                className="inline-flex items-center gap-0.5 rounded-md border pl-2"
                title={t(scope === 'rule' ? 'artifacts.domains.byRule' : 'artifacts.domains.thisTime')}
              >
                <span>{domain}</span>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  className="size-6"
                  aria-label={t('artifacts.domains.revoke', { domain })}
                  onClick={() => {
                    revoke(domain)
                  }}
                >
                  <X aria-hidden className="size-3" />
                </Button>
              </span>
            ))}
          </div>
        )}
        {token !== undefined && (
          <SandboxedPage
            key={revision}
            src={artifactViewSource(token)}
            title={name}
            className="min-h-0 w-full flex-1 rounded-md border bg-white"
            onRequest={onRequest}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

/**
 * The question about a host, in the viewer, naming the page and the host,
 * with Claude Code's answers: "Allow this time", "Allow <domain>, don't ask
 * again" and "Refuse". A page of contaminated or unknown origin is never
 * offered "don't ask again", and the question says why; nor is a host with
 * no registrable domain, or one under a rule Kleia will not loosen.
 */
function HostPrompt({
  question,
  onAnswer,
}: {
  question: HostQuestion
  onAnswer: (question: HostQuestion, choice: HostAnswer) => void
}) {
  const { t } = useTranslation()
  const choose = (choice: HostAnswer) => () => {
    onAnswer(question, choice)
  }
  return (
    <div className="flex flex-col gap-2 rounded-md border bg-card px-3 py-2.5 text-[13px]">
      <p className="font-medium">{t('artifacts.fetch.question', { page: question.page, host: question.host })}</p>
      {question.origin !== 'clean' && (
        <p className="text-[12px] text-muted-foreground">
          {t(question.origin === 'contaminated' ? 'artifacts.fetch.contaminated' : 'artifacts.fetch.unknown')}
        </p>
      )}
      <div className="flex flex-wrap gap-1.5">
        <Button size="sm" variant="primary" onClick={choose('once')}>
          {t('artifacts.fetch.allowOnce')}
        </Button>
        {question.origin === 'clean' && question.always && (
          <Button size="sm" variant="secondary" onClick={choose('always')}>
            {t('artifacts.fetch.allowAlways', { domain: question.domain })}
          </Button>
        )}
        <Button size="sm" onClick={choose('refuse')}>
          {t('artifacts.fetch.refuse')}
        </Button>
      </div>
    </div>
  )
}
