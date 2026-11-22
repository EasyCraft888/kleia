import { useId } from 'react'
import { useTranslation } from '@/shared/i18n'
import { keywordMessage, type FieldError } from '@/shared/ui/form'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import { errorsOf, recipientFields, type DraftProblems, type DraftText, type RecipientField } from '../model/draft'

export interface EmailViewProps {
  /** The sender address, read-only: the account cannot be changed here. */
  from: string
  draft: DraftText
  problems: DraftProblems
  onChange: (draft: DraftText) => void
}

const labelKey: Record<RecipientField, 'validation.to' | 'validation.cc' | 'validation.bcc'> = {
  to: 'validation.to',
  cc: 'validation.cc',
  bcc: 'validation.bcc',
}

/** Email draft (E10-5): sender shown, recipients, subject and body editable, checked as the user types. */
export function EmailView({ from, draft, problems, onChange }: EmailViewProps) {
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
    </div>
  )
}
