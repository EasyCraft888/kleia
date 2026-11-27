import { ShieldAlert } from 'lucide-react'
import { useState, type KeyboardEvent } from 'react'
import { Trans, useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog'
import { SchemaForm } from '@/shared/ui/form'
import { Input } from '@/shared/ui/input'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from '../api/approvals'
import { approveLabel, chainLabels, describeAction, filesOf, parseArgs } from '../model/describe'
import { draftArgs, draftOf, draftProblems, draftTextOf, replyToOf, type DraftText } from '../model/draft'
import { CommandView } from './CommandView'
import { EmailView } from './EmailView'
import { FilesView } from './FilesView'
import { PermissionView } from './PermissionView'

export interface ValidationDialogProps {
  queue: readonly PendingApproval[]
  onAnswer: (id: string, answer: Answer) => void
}

type View = 'email' | 'files' | 'command' | 'permission' | 'generic'

type Scope = 'once' | 'session' | 'conversation'

function viewOf(approval: PendingApproval): View {
  if (approval.view === 'permission' && approval.permission != null) {
    return 'permission'
  }
  if (approval.view === 'email') {
    return 'email'
  }
  if (approval.view === 'command' && (approval.details?.['command'] ?? '') !== '') {
    return 'command'
  }
  if (approval.view === 'files' || approval.tool === 'files.delete') {
    return 'files'
  }
  return 'generic'
}

function Request({ approval, position, total, onAnswer }: {
  approval: PendingApproval
  position: number
  total: number
  onAnswer: (answer: Answer) => void
}) {
  const { t, i18n } = useTranslation()
  const exists = (key: string) => i18n.exists(key)
  const args = parseArgs(approval.args)
  const tool = approval.tool ?? ''
  const view = viewOf(approval)
  const offered = approval.scopes ?? []
  const sessionOffered = offered.includes('session')
  // A permission request (ADR 0079): once, or saved for this conversation.
  const permission = view === 'permission' ? approval.permission : undefined
  const choices: readonly Scope[] = permission != null ? ['once', 'conversation'] : ['once', 'session']
  const isOffered = (s: Scope) => (s === 'once' && permission == null) || offered.includes(s)
  // Tainted whatever the reason: a tool set to Ask has the reason "policy" in a
  // tainted conversation too (ADR 0048).
  const tainted = approval.contaminated === true || approval.reason === 'contaminated'

  const files = filesOf(args)
  const [kept, setKept] = useState<ReadonlySet<string>>(new Set())
  const [draftText, setDraftText] = useState<DraftText>(() => draftTextOf(args))
  const [formArgs, setFormArgs] = useState<unknown>(undefined)
  const [scope, setScope] = useState<Scope>(() => choices.find(isOffered) ?? 'once')
  const [note, setNote] = useState('')
  // Approving for the session in a tainted conversation takes a second click.
  const [confirming, setConfirming] = useState(false)
  const taintedSession = tainted && sessionOffered && scope === 'session'

  const selected = new Set(files.map((f) => f.path).filter((p) => !kept.has(p)))
  // The email draft (E10-5), checked as the user types: the backend checks again.
  const draft = draftOf(draftText)
  const emailArgs = view === 'email' ? draftArgs(args, draft) : undefined
  const problems = draftProblems(view === 'email' ? (approval.schema as unknown) : undefined, emailArgs ?? {}, draft)
  const sender = approval.details?.['from'] ?? (typeof args['account'] === 'string' ? args['account'] : '')
  const replyTo = view === 'email' ? replyToOf(approval.details, i18n.language) : undefined
  const editedArgs = (): unknown => {
    if (view === 'files' && kept.size > 0) {
      const remaining = files.filter((f) => selected.has(f.path))
      return Array.isArray(args['files']) ? { ...args, files: remaining } : { ...args, paths: remaining.map((f) => f.path) }
    }
    if (emailArgs !== undefined) {
      return JSON.stringify(emailArgs) !== JSON.stringify(args) ? emailArgs : undefined
    }
    // Arguments edited in the generated form: validated again by the backend.
    return formArgs !== undefined && JSON.stringify(formArgs) !== JSON.stringify(args) ? formArgs : undefined
  }
  const blocked =
    (view === 'files' && files.length > 0 && selected.size === 0) ||
    (view === 'email' && (problems.noRecipient || problems.fields.length > 0))
  const approve = () => {
    if (blocked) {
      return
    }
    if (taintedSession && !confirming) {
      setConfirming(true)
      return
    }
    const answer: Answer = { verdict: 'approved', scope: isOffered(scope) ? scope : 'once' }
    const edited = editedArgs()
    if (edited !== undefined) {
      answer.editedArgs = edited
    }
    onAnswer(answer)
  }
  const refuse = () => {
    onAnswer(note.trim() === '' ? { verdict: 'rejected' } : { verdict: 'rejected', note: note.trim() })
  }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
      event.preventDefault()
      approve()
    }
  }
  const count = view === 'files' ? selected.size : files.length

  return (
    <DialogContent
      closeLabel={t('validation.closeRefuses')}
      className="w-[620px] max-w-[calc(100%-2rem)] gap-0 p-0 sm:max-w-[620px]"
      onEscapeKeyDown={(event) => {
        event.preventDefault()
        refuse()
      }}
      onInteractOutside={(event) => {
        event.preventDefault()
      }}
      onKeyDown={onKeyDown}
    >
      <div className="flex items-center gap-2.5 px-6 pt-5 pr-14">
        <span className="font-semibold text-primary">{t('validation.required')}</span>
        {total > 1 && (
          <span className="text-[12px] text-muted-foreground">{t('validation.counter', { n: position, total })}</span>
        )}
      </div>
      <div className="flex flex-col gap-4 px-6 pt-2 pb-5">
        <DialogTitle className="text-[21px] leading-tight font-semibold">
          {permission != null ? t('validation.permission.title') : describeAction(t, exists, i18n.language, tool, args)}
        </DialogTitle>
        <div className="flex flex-wrap items-center gap-1.5 rounded-md border bg-background px-3 py-2 text-[13px]">
          {chainLabels(t, approval.chain ?? []).map((label, i) => (
            <span key={i} className="flex items-center gap-1.5">
              {label}
              <span aria-hidden className="text-muted-foreground">
                ›
              </span>
            </span>
          ))}
          <code className="rounded-sm bg-card px-1.5 font-mono text-[12px]">{tool}</code>
        </div>
        <DialogDescription asChild>
          <div className="flex flex-col gap-1">
            <strong className="font-semibold text-foreground">
              {t(permission != null ? 'validation.permission.explanation' : 'validation.explanation')}
            </strong>
            {tainted ? (
              <span className="flex items-center gap-1.5 text-brand-800">
                <ShieldAlert aria-hidden className="size-4" />
                {t('validation.reason.contaminated')}
              </span>
            ) : permission != null ? null : approval.reason === 'constraint' ? (
              <span>
                <Trans
                  i18nKey="validation.reason.constraint"
                  values={{ tool }}
                  components={{ code: <code className="font-mono" /> }}
                />
              </span>
            ) : (
              <span>
                <Trans
                  i18nKey="validation.reason.policy"
                  values={{ tool }}
                  components={{ code: <code className="font-mono" />, strong: <strong /> }}
                />
              </span>
            )}
          </div>
        </DialogDescription>
        {view === 'email' && (
          <EmailView from={sender} replyTo={replyTo} draft={draftText} problems={problems} onChange={setDraftText} />
        )}
        {view === 'files' && (
          <FilesView
            files={files}
            selected={selected}
            onToggle={(path, checked) => {
              setKept((current) => {
                const next = new Set(current)
                if (checked) {
                  next.delete(path)
                } else {
                  next.add(path)
                }
                return next
              })
            }}
          />
        )}
        {permission != null && <PermissionView permission={permission} />}
        {view === 'command' && (
          <CommandView
            details={approval.details ?? {}}
            summary={approval.summary ?? ''}
            explaining={approval.explaining === true}
          />
        )}
        {view === 'generic' &&
          (approval.schema !== undefined && approval.schema !== null ? (
            <div className="max-h-72 overflow-y-auto rounded-md border bg-background px-3">
              <SchemaForm schema={approval.schema as unknown} value={formArgs ?? args} onChange={setFormArgs} />
            </div>
          ) : (
            <pre className="m-0 max-h-48 overflow-auto rounded-md border bg-background p-3 font-mono text-[12px]">
              {JSON.stringify(args, null, 2)}
            </pre>
          ))}
        <div className="flex flex-wrap items-center gap-3">
          <ToggleGroup
            type="single"
            aria-label={t('validation.scope')}
            value={scope}
            onValueChange={(value) => {
              const next = choices.find((c) => c === value)
              if (next !== undefined) {
                setScope(next)
                setConfirming(false)
              }
            }}
          >
            {choices.map((choice) =>
              isOffered(choice) ? (
                <ToggleGroupItem key={choice} value={choice}>
                  {t(`validation.${choice}`)}
                </ToggleGroupItem>
              ) : (
                <Tooltip key={choice}>
                  <TooltipTrigger asChild>
                    <span tabIndex={0}>
                      <ToggleGroupItem value={choice} disabled>
                        {t(`validation.${choice}`)}
                      </ToggleGroupItem>
                    </span>
                  </TooltipTrigger>
                  <TooltipContent>{t(unavailable(choice, permission?.aboveCeiling === true))}</TooltipContent>
                </Tooltip>
              ),
            )}
          </ToggleGroup>
          <Input
            aria-label={t('validation.note')}
            placeholder={t('validation.note')}
            className="min-w-48 flex-1"
            value={note}
            onChange={(e) => {
              setNote(e.target.value)
            }}
          />
        </div>
        {taintedSession && (
          <Alert variant="taint" className="rounded-md border">
            <ShieldAlert aria-hidden />
            <AlertDescription>
              {t(confirming ? 'validation.taintedSession.confirm' : 'validation.taintedSession.warning')}
            </AlertDescription>
          </Alert>
        )}
      </div>
      <div className="flex items-center gap-2 border-t px-6 py-3">
        {view === 'files' && kept.size > 0 ? (
          <span className="text-[12px] font-medium">{t('validation.kept', { count: kept.size })}</span>
        ) : (
          <span className="font-mono text-[11px] text-muted-foreground">{t('validation.shortcuts')}</span>
        )}
        <Button className="ml-auto" onClick={refuse}>
          {t('validation.refuse')}
        </Button>
        <Button variant="primary" onClick={approve} disabled={blocked}>
          {confirming && taintedSession
            ? t('validation.taintedSession.approve')
            : permission != null
              ? t('validation.permission.grant')
              : approveLabel(t, exists, tool, count)}
        </Button>
      </div>
    </DialogContent>
  )
}

/** Why a scope is not offered, as a locale key. */
function unavailable(scope: Scope, aboveCeiling: boolean) {
  if (scope === 'conversation') {
    return aboveCeiling ? 'validation.conversationAboveCeiling' : 'validation.conversationUnavailable'
  }
  return scope === 'session' ? 'validation.sessionUnavailable' : 'validation.onceUnavailable'
}

/**
 * Validation dialog (E7-6): the oldest pending request, in plain language.
 * Focus is trapped; Esc and the close button refuse; no answer, no
 * execution.
 */
export function ValidationDialog({ queue, onAnswer }: ValidationDialogProps) {
  const current = queue[0]
  return (
    <Dialog open={current !== undefined}>
      {current !== undefined && (
        <Request
          key={current.id}
          approval={current}
          position={1}
          total={queue.length}
          onAnswer={(answer) => {
            onAnswer(current.id, answer)
          }}
        />
      )}
    </Dialog>
  )
}

