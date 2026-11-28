import { ArrowLeft } from 'lucide-react'
import { useEffect, useRef, type MouseEvent, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { openContactLink, type ContactCard } from '../api/contacts'
import { addressLines, formatBirthday, mailtoHref, telHref } from '../model/card'
import { useContact } from '../model/useContacts'

const LABELS = ['home', 'work', 'mobile', 'other'] as const
type LabelName = (typeof LABELS)[number]

function labelOf(label: string): LabelName {
  return (LABELS as readonly string[]).includes(label) ? (label as LabelName) : 'other'
}

/** A section of the card: a heading and its lines. */
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-[12px] text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 flex-col gap-0.5 break-words">{children}</dd>
    </div>
  )
}

/** A mailto: or tel: link, opened by the system rather than in Kleia. */
function ContactLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a
      href={href}
      className="text-primary underline-offset-2 hover:underline"
      onClick={(e: MouseEvent) => {
        e.preventDefault()
        openContactLink(href)
      }}
    >
      {children}
    </a>
  )
}

function Body({ contact }: { contact: ContactCard }) {
  const { t, i18n } = useTranslation()
  const tr = t as unknown as (key: string) => string
  const kindKey = `modules.contacts.kinds.${contact.kind}.label`
  const kind = i18n.exists(kindKey) ? tr(kindKey) : contact.kind
  const emails = contact.emails ?? []
  const phones = contact.phones ?? []
  const addresses = contact.addresses ?? []
  const urls = contact.urls ?? []
  const groups = contact.groups ?? []
  const role = [contact.jobTitle, contact.organization].filter((s) => s !== '').join(' · ')
  const label = (l: string) => t(`contacts.panel.label.${labelOf(l)}`)
  // The card takes the keyboard focus on its heading once it is read: a
  // keyboard or screen reader user lands on the contact opened.
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    heading.current?.focus()
  }, [])
  return (
    <>
      <div className="flex flex-col gap-0.5">
        <h2 ref={heading} tabIndex={-1} className="text-[15px] font-semibold break-words outline-none">
          {contact.name === '' ? t('contacts.panel.unnamed') : contact.name}
        </h2>
        {contact.nickname !== '' && <p className="text-[12px] text-muted-foreground">{contact.nickname}</p>}
        {role !== '' && <p className="text-[13px]">{role}</p>}
      </div>
      <dl className="flex flex-col gap-3">
        {emails.length > 0 && (
          <Field label={t('contacts.panel.emails')}>
            {emails.map((e, i) => (
              <span key={`${String(i)}:${e.value}`}>
                <ContactLink href={mailtoHref(e.value)}>{e.value}</ContactLink>{' '}
                <span className="text-[12px] text-muted-foreground">{label(e.label)}</span>
              </span>
            ))}
          </Field>
        )}
        {phones.length > 0 && (
          <Field label={t('contacts.panel.phones')}>
            {phones.map((p, i) => (
              <span key={`${String(i)}:${p.value}`}>
                <ContactLink href={telHref(p.value)}>{p.value}</ContactLink>{' '}
                <span className="text-[12px] text-muted-foreground">{label(p.label)}</span>
              </span>
            ))}
          </Field>
        )}
        {addresses.length > 0 && (
          <Field label={t('contacts.panel.addresses')}>
            {addresses.map((a, i) => (
              <address key={i} className="not-italic">
                {addressLines(a).map((line, j) => (
                  <span key={`${String(j)}:${line}`} className="block">
                    {line}
                  </span>
                ))}
                <span className="text-[12px] text-muted-foreground">{label(a.label)}</span>
              </address>
            ))}
          </Field>
        )}
        {contact.birthday !== '' && (
          <Field label={t('contacts.panel.birthday')}>
            <span>{formatBirthday(contact.birthday, i18n.language)}</span>
          </Field>
        )}
        {urls.length > 0 && (
          <Field label={t('contacts.panel.websites')}>
            {urls.map((u, i) => (
              <span key={`${String(i)}:${u}`}>{u}</span>
            ))}
          </Field>
        )}
        {groups.length > 0 && (
          <Field label={t('contacts.panel.groups')}>
            <span className="flex flex-wrap gap-1.5">
              {groups.map((g, i) => (
                <Badge key={`${String(i)}:${g}`} variant="outline">
                  {g}
                </Badge>
              ))}
            </span>
          </Field>
        )}
        <Field label={t('contacts.panel.source')}>
          <span>
            {contact.address === ''
              ? t('contacts.panel.sourceValue', { account: contact.account, kind })
              : t('contacts.panel.sourceWithAddress', { account: contact.account, kind, address: contact.address })}
          </span>
        </Field>
      </dl>
    </>
  )
}

/** A contact's card, read-only: everything but its notes. */
export function ContactCardView({ contactRef, onBack }: { contactRef: string; onBack: () => void }) {
  const { t } = useTranslation()
  const { contact, failure } = useContact(contactRef)
  return (
    <div className="flex min-h-full flex-col gap-3 p-4">
      <Button variant="ghost" size="sm" className="self-start" onClick={onBack}>
        <ArrowLeft aria-hidden />
        {t('contacts.panel.back')}
      </Button>
      {failure !== undefined && (
        <p role="alert">
          <ErrorMessage error={failure} />
        </p>
      )}
      {failure === undefined && contact === undefined && (
        <p className="text-muted-foreground">{t('contacts.panel.loading')}</p>
      )}
      {contact !== undefined && <Body contact={contact} />}
    </div>
  )
}
