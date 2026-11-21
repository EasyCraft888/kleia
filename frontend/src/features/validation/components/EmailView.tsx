import { useTranslation } from '@/shared/i18n'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'

export interface EmailDraft {
  to: string
  subject: string
  body: string
}

/** Email draft: To and Subject shown, body editable. */
export function EmailView({ draft, onChange }: { draft: EmailDraft; onChange: (draft: EmailDraft) => void }) {
  const { t } = useTranslation()
  return (
    <div className="rounded-md border bg-background">
      <div className="grid grid-cols-[72px_1fr] items-center gap-x-3 gap-y-1 border-b px-3 py-2">
        <span className="text-[12px] text-muted-foreground">{t('validation.to')}</span>
        <span className="truncate">{draft.to}</span>
        <span className="text-[12px] text-muted-foreground">{t('validation.subject')}</span>
        <Input
          aria-label={t('validation.subject')}
          className="h-7 border-0 px-0"
          value={draft.subject}
          onChange={(e) => {
            onChange({ ...draft, subject: e.target.value })
          }}
        />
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
