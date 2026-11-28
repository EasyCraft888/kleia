import { ArrowLeft, Paperclip } from 'lucide-react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import type { EmailAddress, MessageView as Message } from '../api/email'
import { useMessage } from '../model/useMessage'
import { SafeHtml } from './SafeHtml'

const address = (a: EmailAddress) => (a.name === '' ? a.email : `${a.name} <${a.email}>`)

function Header({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex gap-2 text-[12px]">
      <dt className="w-10 shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words">{value}</dd>
    </div>
  )
}

function Body({ message }: { message: Message }) {
  const { t, i18n } = useTranslation()
  const attachments = message.attachments ?? []
  const cc = message.cc ?? []
  return (
    <>
      <h2 className="text-[15px] font-semibold">{message.subject}</h2>
      <dl className="flex flex-col gap-0.5">
        <Header label={t('email.from')} value={address(message.from)} />
        <Header label={t('email.to')} value={(message.to ?? []).map(address).join(', ')} />
        {cc.length > 0 && <Header label={t('email.cc')} value={cc.map(address).join(', ')} />}
        <Header
          label={t('email.date')}
          value={new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }).format(
            new Date(message.date),
          )}
        />
        <Header label={t('email.account')} value={message.account} />
      </dl>
      {attachments.length > 0 && (
        <section aria-label={t('email.attachments')} className="flex flex-wrap gap-1.5">
          {attachments.map((a, i) => (
            <Badge key={`${a.name}-${String(i)}`} variant="outline">
              <Paperclip aria-hidden className="size-3" />
              <span>{a.name}</span>
              <span className="text-muted-foreground">{formatBytes(a.size, i18n.language)}</span>
            </Badge>
          ))}
        </section>
      )}
      {message.html === '' ? (
        <p className="whitespace-pre-wrap break-words text-[13px]">{message.text}</p>
      ) : (
        <>
          <p className="text-[12px] text-muted-foreground">{t('email.remoteNotLoaded')}</p>
          <SafeHtml html={message.html} />
        </>
      )}
      {message.truncated && <p className="text-[12px] text-muted-foreground">{t('email.truncated')}</p>}
    </>
  )
}

/** A message read in the panel: headers, attachments described, body. */
export function MessageView({ id, onBack }: { id: string; onBack: () => void }) {
  const { t } = useTranslation()
  const { message, failure } = useMessage(id)
  return (
    <div className="flex min-h-full flex-col gap-3 p-4">
      <Button variant="ghost" size="sm" className="self-start" onClick={onBack}>
        <ArrowLeft aria-hidden />
        {t('email.back')}
      </Button>
      {failure !== undefined && <ErrorMessage error={failure} />}
      {message !== undefined && <Body message={message} />}
    </div>
  )
}
