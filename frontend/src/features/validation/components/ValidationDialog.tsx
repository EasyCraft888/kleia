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
import { attachmentsLimitOf, attachmentsOf } from '../model/attachments'
import { contactChangeOf } from '../model/contact'
import { approveLabel, chainLabels, describeAction, filesOf, isRecord, parseArgs } from '../model/describe'
import { draftArgs, draftOf, draftProblems, draftTextOf, replyToOf, type DraftText } from '../model/draft'
import { eventChangeOf } from '../model/event'
import { CalendarView } from './CalendarView'
import { CommandView } from './CommandView'
import { ContactView } from './ContactView'
import { EmailView } from './EmailView'
import { EscalationView } from './EscalationView'
import { FilesView } from './FilesView'
import { PermissionView } from './PermissionView'

export interface ValidationDialogProps {
  queue: readonly PendingApproval[]
  onAnswer: (id: string, answer: Answer) => void
}

type View = 'email' | 'files' | 'command' | 'permission' | 'generic'

type Scope = 'once' | 'session' | 'conversation'

/** Where "yes, always, even in contaminated conversations" is saved (ADR 0079). */
type Where = 'conversation' | 'defaults'

const WHERES: readonly Where[] = ['conversation', 'defaults']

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

function Request({
  approval,
  position,
  total,
  onAnswer,
}: {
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
  // A permission request (ADR 0079): once, or saved for this conversation.
  const permission = view === 'permission' ? approval.permission : undefined
  // Tainted whatever the reason: a tool set to Ask has the reason "policy" in a
  // tainted conversation too (ADR 0048).
  const tainted = approval.contaminated === true || approval.reason === 'contaminated'
  // In a tainted conversation: "yes, this time" and, unless the strict rule, a
  // once-only tool or an action outside its constraints hides it, "yes,
  // always, even in contaminated conversations", saved where the user
  // chooses (ADR 0079). A permission asked at "Ask before each call" keeps
  // its usual choices: "always" would mean never asking.
  const dedicated = tainted && (permission == null || permission.level === 'auto')
  // Kleia's own reasons to confirm this call one by one (ADR 0088): "yes,
  // this time" only, nothing else shown.
  const escalations = approval.escalations ?? []
  const escalated = escalations.length > 0
  // A page edited outside Kleia (ADR 0088): its change may be written as a
  // new page beside it instead, an edit of the arguments (ADR 0023).
  const besideOffered = escalations.includes('artifact.edited_outside')
  const wheres = dedicated && !escalated ? WHERES.filter((w) => offered.includes(w)) : []
  const choices: readonly Scope[] = escalated
    ? ['once']
    : dedicated
      ? wheres.length > 0
        ? ['once', 'conversation']
        : ['once']
      : permission != null
        ? ['once', 'conversation']
        : ['once', 'session']
  const isOffered = (s: Scope) =>
    dedicated && s === 'conversation' ? wheres.length > 0 : (s === 'once' && permission == null) || offered.includes(s)
  const choiceLabel = (s: Scope) =>
    dedicated
      ? t(s === 'once' ? 'validation.contaminated.once' : 'validation.contaminated.always')
      : t(`validation.${s}`)

  const files = filesOf(args)
  const [kept, setKept] = useState<ReadonlySet<string>>(new Set())
  const [draftText, setDraftText] = useState<DraftText>(() => draftTextOf(args))
  // The attachments the user unchecked, by their index in attachments (E46-3).
  const [removed, setRemoved] = useState<ReadonlySet<number>>(new Set())
  const [formArgs, setFormArgs] = useState<unknown>(undefined)
  const [scope, setScope] = useState<Scope>(() => choices.find(isOffered) ?? 'once')
  const [note, setNote] = useState('')
  const [where, setWhere] = useState<Where>(() => wheres[0] ?? 'conversation')
  const always = dedicated && scope === 'conversation' && wheres.length > 0
  // Outside its constraints, "always" would widen them: this time only.
  const outsideOnce = dedicated && !escalated && wheres.length === 0 && approval.reason === 'constraint'

  const selected = new Set(files.map((f) => f.path).filter((p) => !kept.has(p)))
  // The email draft (E10-5), checked as the user types: the backend checks again.
  const draft = draftOf(draftText)
  const emailArgs = view === 'email' ? draftArgs(args, draft, removed) : undefined
  const attachments = view === 'email' ? attachmentsOf(args) : undefined
  const problems = draftProblems(view === 'email' ? (approval.schema as unknown) : undefined, emailArgs ?? {}, draft)
  const sender = approval.details?.['from'] ?? (typeof args['account'] === 'string' ? args['account'] : '')
  const replyTo = view === 'email' ? replyToOf(approval.details, i18n.language) : undefined
  // A calendar write (E29-5): the event it applies to, as read before asking.
  // A creation shows what the form holds now, not what was prepared.
  const eventChange =
    approval.view === 'calendar'
      ? eventChangeOf(tool, approval.details, i18n.language, { prepared: args, current: formArgs ?? args })
      : undefined
  // A contact write (E28-5): the contact it applies to, as read before asking.
  const contactChange =
    approval.view === 'contacts'
      ? contactChangeOf(tool, approval.details, { prepared: args, current: formArgs ?? args })
      : undefined
  const editedArgs = (): unknown => {
    if (view === 'files' && kept.size > 0) {
      const remaining = files.filter((f) => selected.has(f.path))
      return Array.isArray(args['files'])
        ? { ...args, files: remaining }
        : { ...args, paths: remaining.map((f) => f.path) }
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
    const answer: Answer = always
      ? { verdict: 'approved', scope: where, evenContaminated: true }
      : { verdict: 'approved', scope: isOffered(scope) ? scope : 'once' }
    const edited = editedArgs()
    if (edited !== undefined) {
      answer.editedArgs = edited
    }
    onAnswer(answer)
  }
  const writeBeside = () => {
    const base = isRecord(formArgs) ? formArgs : args
    onAnswer({ verdict: 'approved', scope: 'once', editedArgs: { ...base, beside: true } })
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
            {tainted && (
              <span className="flex items-center gap-1.5 text-brand-800">
                <ShieldAlert aria-hidden className="size-4" />
                {t('validation.reason.contaminated')}
              </span>
            )}
            {/* The confirmation's own reason, tainted or not: only an action the
                taint alone escalated has none, and Kleia states its own
                escalations below. */}
            {permission != null || escalated || approval.reason === 'contaminated' ? null : approval.reason ===
              'constraint' ? (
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
          <EmailView
            from={sender}
            replyTo={replyTo}
            draft={draftText}
            problems={problems}
            onChange={setDraftText}
            contaminated={approval.contaminated === true}
            attachments={
              attachments === undefined
                ? undefined
                : {
                    attachments,
                    removed,
                    limit: attachmentsLimitOf(approval.details),
                    onToggle: (index, checked) => {
                      setRemoved((current) => toggled(current, index, !checked))
                    },
                  }
            }
          />
        )}
        {view === 'files' && (
          <FilesView
            files={files}
            selected={selected}
            onToggle={(path, checked) => {
              setKept((current) => toggled(current, path, !checked))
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
        {escalated && <EscalationView escalations={escalations} details={approval.details ?? {}} />}
        {eventChange !== undefined && <CalendarView change={eventChange} />}
        {contactChange !== undefined && <ContactView change={contactChange} />}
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
              }
            }}
          >
            {choices.map((choice) =>
              isOffered(choice) ? (
                <ToggleGroupItem key={choice} value={choice}>
                  {choiceLabel(choice)}
                </ToggleGroupItem>
              ) : (
                <Tooltip key={choice}>
                  <TooltipTrigger asChild>
                    <span tabIndex={0}>
                      <ToggleGroupItem value={choice} disabled>
                        {choiceLabel(choice)}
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
        {always && (
          <ToggleGroup
            type="single"
            aria-label={t('validation.contaminated.where')}
            value={where}
            onValueChange={(value) => {
              const next = wheres.find((w) => w === value)
              if (next !== undefined) {
                setWhere(next)
              }
            }}
          >
            {wheres.map((w) => (
              <ToggleGroupItem key={w} value={w}>
                {t(`validation.contaminated.${w}`)}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        )}
        {outsideOnce && <p className="text-[12px] text-muted-foreground">{t('validation.contaminated.outsideOnce')}</p>}
        {escalated && <p className="text-[12px] text-muted-foreground">{t('validation.escalation.onceOnly')}</p>}
        {tainted && (
          <Alert variant="taint" className="rounded-md border">
            <ShieldAlert aria-hidden />
            <AlertDescription>
              {t(always ? 'validation.contaminated.alwaysWarning' : 'validation.contaminated.warning')}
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
        {besideOffered && <Button onClick={writeBeside}>{t('validation.escalation.writeBeside')}</Button>}
        <Button variant="primary" onClick={approve} disabled={blocked}>
          {permission != null ? t('validation.permission.grant') : approveLabel(t, exists, tool, count)}
        </Button>
      </div>
    </DialogContent>
  )
}

/** A copy of a set, with value in it when member, out of it otherwise. */
function toggled<T>(current: ReadonlySet<T>, value: T, member: boolean): ReadonlySet<T> {
  const next = new Set(current)
  if (member) {
    next.add(value)
  } else {
    next.delete(value)
  }
  return next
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
