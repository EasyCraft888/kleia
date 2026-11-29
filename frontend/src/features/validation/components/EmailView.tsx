import { useId } from 'react'
import { useTranslation } from '@/shared/i18n'
import { keywordMessage, type FieldError } from '@/shared/ui/form'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import {
  errorsOf,
  recipientFields,
  replyLine,
  type DraftProblems,
  type DraftText,
  type RecipientField,
  type ReplyTo,
} from '../model/draft'
import { AttachmentsView, type AttachmentsViewProps } from './AttachmentsView'

export interface EmailViewProps {
  /** The sender address, read-only: the account cannot be changed here. */
  from: string
  /** The original a reply answers, read-only (E10-10). */
  replyTo?: ReplyTo | undefined
  draft: DraftText
  problems: DraftProblems
  onChange: (draft: DraftText) => void
  /** The draft's attachments (E46-3), under its body; none without. */
  attachments?: Omit<AttachmentsViewProps, 'contaminated'> | undefined
  /** The conversation holds external content (ADR 0048): the attachments warn (E46-4). */
  contaminated?: boolean | undefined
}

const labelKey: Record<RecipientField, 'validation.to' | 'validation.cc' | 'validation.bcc'> = {
  to: 'validation.to',
  cc: 'validation.cc',
  bcc: 'validation.bcc',
}

/**
 * Email draft (E10-5): sender shown, recipients, subject and body editable,
 * checked as the user types. A reply (E10-10) shows the original it answers
 * on one read-only line of plain text. Its attachments (E46-3) are listed
 * under the body, with a warning in a contaminated conversation (E46-4).
 */
export function EmailView({ from, replyTo, draft, problems, onChange, attachments, contaminated }: EmailViewProps) {
  const { t, i18n } = useTranslation()
  const id = useId()
  const tr = t as unknown as (key: string, params: Record<string, string>) => string
  const messages = (errors: readonly FieldError[]) => [
    ...new Set(errors.map((e) => keywordMessage(tr, (k) => i18n.exists(k), e.keyword, e.params))),
  ]
  const field = (name: RecipientField | 'subject') => {
    const label = name === 'subject' ? t('validation.subject') : t(labelKey[name])
    const errors = messages(errorsOf(problems.fields, name))
    const invalid = errors.length > 0
    return (
      <div key={name} className="contents">
        <span className="text-[12px] text-muted-foreground">{label}</span>
        <div className="flex min-w-0 flex-col">
          <Input
            aria-label={label}
            aria-invalid={invalid}
            aria-describedby={invalid ? `${id}-${name}` : undefined}
            className="h-7 border-0 px-0"
            value={draft[name]}
            onChange={(e) => {
              onChange({ ...draft, [name]: e.target.value })
            }}
          />
          {invalid && (
            <span id={`${id}-${name}`} className="text-[12px] text-primary">
              {errors.join(' ')}
            </span>
          )}
        </div>
      </div>
    )
  }
  return (
    <div className="rounded-md border bg-background">
      {replyTo !== undefined && (
        <p className="truncate border-b px-3 py-1.5 text-[12px] text-muted-foreground">
          {t('validation.replyTo', { original: replyLine(replyTo) })}
        </p>
      )}
      <div className="grid grid-cols-[72px_1fr] items-center gap-x-3 gap-y-1 border-b px-3 py-2">
        <span className="text-[12px] text-muted-foreground">{t('validation.from')}</span>
        <span className="truncate">{from}</span>
        {recipientFields.map(field)}
        <span />
        <span className="text-[11px] text-muted-foreground">
          {problems.noRecipient ? (
            <span className="font-medium text-primary">{t('validation.noRecipient')}</span>
          ) : (
            t('validation.recipientsHint')
          )}
        </span>
        {field('subject')}
      </div>
      <Textarea
        aria-label={t('validation.body')}
        className="max-h-56 min-h-24 text-[13px]"
        value={draft.body}
        onChange={(e) => {
          onChange({ ...draft, body: e.target.value })
        }}
      />
      {attachments !== undefined && <AttachmentsView {...attachments} contaminated={contaminated} />}
    </div>
  )
}
