import { BookUser, RefreshCw, Search, TriangleAlert } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { ErrorMessage, toAppError, useErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import type { AccountFailure, ContactItem } from '../api/contacts'
import { useContacts, type ContactsState } from '../model/useContacts'
import { ContactCardView } from './ContactCardView'

export interface ContactsPanelProps {
  /** Opens Settings › Contacts, where the sources are turned on and added. */
  onOpenSettings?: () => void
}

/** No contacts source is turned on: they are in Settings › Contacts. */
function NoSource({ onOpenSettings }: ContactsPanelProps) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-center gap-2 p-6 text-center">
      <BookUser aria-hidden className="size-6 text-muted-foreground" />
      <p className="font-medium">{t('contacts.panel.noSource')}</p>
      <p className="text-[12px] text-muted-foreground">{t('contacts.panel.noSourceHint')}</p>
      {onOpenSettings !== undefined && (
        <Button variant="link" onClick={onOpenSettings}>
          {t('contacts.panel.openSettings')}
        </Button>
      )}
    </div>
  )
}

/** The sources that did not answer, each by its error, beside the others' contacts. */
function Failures({ failures, all }: { failures: AccountFailure[]; all: boolean }) {
  const { t } = useTranslation()
  const message = useErrorMessage()
  return (
    <Alert role="alert">
      <TriangleAlert aria-hidden className="text-primary" />
      <AlertDescription>
        <p className="font-medium">{all ? t('contacts.panel.allFailed') : t('contacts.panel.someFailed')}</p>
        {failures.map((f) => (
          <p key={f.account} className="text-[12px] text-muted-foreground">
            {toAppError(f.error).params['account'] === f.account
              ? message(f.error)
              : t('contacts.panel.accountFailure', { account: f.account, error: message(f.error) })}
          </p>
        ))}
      </AlertDescription>
    </Alert>
  )
}

/** The search box and the account and group filters. */
function Filters({ state }: { state: ContactsState }) {
  const { t } = useTranslation()
  const { sources, groups, filter } = state
  const shown = filter.account === '' ? groups : groups.filter((g) => g.account === filter.account)
  const several = sources.length > 1
  return (
    <div className="flex flex-col gap-2 px-4 pt-2">
      <div className="relative">
        <Search aria-hidden className="absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input
          type="search"
          className="pl-7"
          aria-label={t('contacts.panel.search')}
          placeholder={t('contacts.panel.searchPlaceholder')}
          value={filter.text}
          onChange={(e) => {
            state.setText(e.target.value)
          }}
        />
      </div>
      <div className="flex gap-2">
        {several && (
          <select
            aria-label={t('contacts.panel.account')}
            className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-[13px]"
            value={filter.account}
            onChange={(e) => {
              state.setAccount(e.target.value)
            }}
          >
            <option value="">{t('contacts.panel.allAccounts')}</option>
            {sources.map((s) => (
              <option key={s.id} value={s.id}>
                {s.address === '' ? s.id : t('contacts.panel.accountOption', { account: s.id, address: s.address })}
              </option>
            ))}
          </select>
        )}
        {shown.length > 0 && (
          <select
            aria-label={t('contacts.panel.group')}
            className="h-8 min-w-0 flex-1 rounded-md border bg-background px-2 text-[13px]"
            value={filter.group}
            onChange={(e) => {
              state.setGroup(e.target.value)
            }}
          >
            <option value="">{t('contacts.panel.allGroups')}</option>
            {shown.map((g) => (
              <option key={g.ref} value={g.ref}>
                {several && filter.account === ''
                  ? t('contacts.panel.groupOption', { group: g.name, account: g.account })
                  : g.name}
              </option>
            ))}
          </select>
        )}
      </div>
    </div>
  )
}

/**
 * The contacts, sorted by name: name, organization, first email, account.
 * The row of `focused` (the contact whose card was just left) takes the
 * keyboard focus.
 */
function ContactList({
  contacts,
  onOpen,
  focused,
}: {
  contacts: ContactItem[]
  onOpen: (ref: string) => void
  focused: string | undefined
}) {
  const { t } = useTranslation()
  const rows = useRef(new Map<string, HTMLButtonElement>())
  useEffect(() => {
    if (focused !== undefined) {
      rows.current.get(focused)?.focus()
    }
  }, [focused])
  return (
    <ul className="flex flex-col" aria-label={t('contacts.panel.list')}>
      {contacts.map((c) => (
        <li key={c.ref} className="border-b border-border last:border-b-0">
          <button
            ref={(el) => {
              if (el === null) {
                rows.current.delete(c.ref)
              } else {
                rows.current.set(c.ref, el)
              }
            }}
            type="button"
            className="flex w-full cursor-pointer flex-col gap-0.5 px-4 py-2 text-left hover:bg-accent"
            onClick={() => {
              onOpen(c.ref)
            }}
          >
            <span className="flex items-center gap-2">
              <span className="truncate font-medium">{c.name === '' ? t('contacts.panel.unnamed') : c.name}</span>
              <Badge variant="outline" className="ml-auto shrink-0">
                {c.account}
              </Badge>
            </span>
            {c.organization !== '' && (
              <span className="truncate text-[12px] text-muted-foreground">{c.organization}</span>
            )}
            {c.email !== '' && <span className="truncate text-[12px] text-muted-foreground">{c.email}</span>}
          </button>
        </li>
      ))}
    </ul>
  )
}

function Listing({
  state,
  onOpen,
  focused,
  onOpenSettings,
}: { state: ContactsState; onOpen: (ref: string) => void; focused: string | undefined } & ContactsPanelProps) {
  const { t } = useTranslation()
  const { page, failure, loading, refresh, filter } = state
  let content
  if (failure !== undefined) {
    content =
      toAppError(failure).code === 'contacts.no_account' ? (
        <NoSource {...(onOpenSettings === undefined ? {} : { onOpenSettings })} />
      ) : (
        <div className="p-4" role="alert">
          <ErrorMessage error={failure} />
        </div>
      )
  } else if (page === undefined) {
    content = <p className="p-4 text-muted-foreground">{t('contacts.panel.loading')}</p>
  } else {
    const failures = page.errors ?? []
    const contacts = page.contacts ?? []
    const filtered = filter.text !== '' || filter.group !== '' || filter.account !== ''
    // "No contacts could be read" only when every source asked failed: with
    // one that answered, an empty list still says no contact matches.
    const asked = filter.account === '' ? state.sources.map((s) => s.id) : [filter.account]
    const allFailed = failures.length > 0 && asked.every((id) => failures.some((f) => f.account === id))
    content = (
      <>
        {failures.length > 0 && (
          <div className="p-4 pb-2">
            <Failures failures={failures} all={allFailed} />
          </div>
        )}
        {contacts.length > 0 ? (
          <ContactList contacts={contacts} onOpen={onOpen} focused={focused} />
        ) : (
          !allFailed && (
            <p className="p-4 text-muted-foreground">
              {filtered ? t('contacts.panel.noMatch') : t('contacts.panel.empty')}
            </p>
          )
        )}
        {page.truncated && <p className="p-4 text-[12px] text-muted-foreground">{t('contacts.panel.truncated')}</p>}
      </>
    )
  }
  const noSource = failure !== undefined && toAppError(failure).code === 'contacts.no_account'
  return (
    <div className="flex flex-col gap-2">
      <div className="flex justify-end px-4 pt-2">
        <Button variant="ghost" size="sm" onClick={refresh}>
          <RefreshCw aria-hidden className={loading ? 'animate-spin' : undefined} />
          {t('contacts.panel.refresh')}
        </Button>
      </div>
      {!noSource && <Filters state={state} />}
      {content}
    </div>
  )
}

/**
 * The contacts panel (E28-7): the contacts of every enabled contacts source,
 * searched and filtered by account and group, and a contact's card.
 * Read-only: editing goes through the assistant, and nothing read here is
 * brought into a conversation.
 */
export function ContactsPanel({ onOpenSettings }: ContactsPanelProps = {}) {
  // The listing is kept while a card is open: going back shows it again.
  const state = useContacts()
  const [opened, setOpened] = useState<string | undefined>(undefined)
  // The contact whose card was left: its row takes the focus back.
  const [left, setLeft] = useState<string | undefined>(undefined)
  if (opened !== undefined) {
    return (
      <ContactCardView
        contactRef={opened}
        onBack={() => {
          setLeft(opened)
          setOpened(undefined)
        }}
      />
    )
  }
  return (
    <Listing
      state={state}
      onOpen={(ref) => {
        setLeft(undefined)
        setOpened(ref)
      }}
      focused={left}
      {...(onOpenSettings === undefined ? {} : { onOpenSettings })}
    />
  )
}
