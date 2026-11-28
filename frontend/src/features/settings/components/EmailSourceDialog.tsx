import { useEffect, useId, useRef, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import {
  addEmailSource,
  contactAccounts,
  emailAccounts,
  emailFolders,
  replaceEmailSource,
  type EmailSource,
  type KnowledgeEmailAccountView,
} from '../api/knowledge'
import {
  draftOf,
  invalidSenders,
  monthsBefore,
  newDraft,
  senders,
  SINCE_PRESETS,
  sourceOf,
  type EmailDestination,
  type EmailDraft,
} from '../model/emailSource'
import { ContactRulesField } from './ContactRulesField'

export interface EmailSourceDialogProps {
  /** The scope the source is added to or edited in. */
  scope: string
  /** The source edited; none adds one. */
  editing?: EmailSource
  /**
   * Where the indexed emails go off this computer: their content to the
   * remote embedder and the remote store, their attachments to the remote
   * document modules. Empty: no warning.
   */
  destinations: EmailDestination[]
  onClose: () => void
  /** Called once the source is saved. */
  onSaved: () => void
}

/** The folders of the account picked: loading, listed, or its failure. */
type Folders = { state: 'loading' } | { state: 'listed'; names: string[] } | { state: 'failed'; failure: unknown }

function useFolders(account: string): Folders | undefined {
  // The answer for one account: another account picked meanwhile is loading.
  const [answer, setAnswer] = useState<{ account: string; folders: Folders } | undefined>(undefined)
  useEffect(() => {
    if (account === '') {
      return
    }
    let current = true
    emailFolders(account)
      .then((names) => {
        if (current) {
          setAnswer({ account, folders: { state: 'listed', names } })
        }
      })
      .catch((failure: unknown) => {
        if (current) {
          setAnswer({ account, folders: { state: 'failed', failure } })
        }
      })
    return () => {
      current = false
    }
  }, [account])
  if (account === '') {
    return undefined
  }
  return answer?.account === account ? answer.folders : { state: 'loading' }
}

function AccountPicker({
  accounts,
  value,
  disabled,
  onChange,
}: {
  accounts: KnowledgeEmailAccountView[]
  value: string
  disabled: boolean
  onChange: (account: string) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  return (
    <fieldset className="flex flex-col gap-1">
      <legend className="mb-1 font-medium">{t('settings.knowledge.emails.account')}</legend>
      {accounts.length === 0 && <p className="text-muted-foreground">{t('settings.knowledge.emails.noAccount')}</p>}
      {accounts.map((a) => {
        const reason = `${id}-${a.id}`
        return (
          <div key={a.id} className="flex flex-col">
            <label
              className={a.indexable ? 'flex items-center gap-2' : 'flex items-center gap-2 text-muted-foreground'}
            >
              <input
                type="radio"
                name={`${id}-account`}
                checked={value === a.id}
                disabled={disabled || !a.indexable}
                aria-describedby={a.indexable ? undefined : reason}
                onChange={() => {
                  onChange(a.id)
                }}
              />
              <span className="font-mono">{a.id}</span>
            </label>
            {!a.indexable && (
              <p id={reason} className="ml-6 text-[12px] text-muted-foreground">
                <ErrorMessage error={{ code: a.reason, params: { account: a.id } }} />
              </p>
            )}
          </div>
        )
      })}
    </fieldset>
  )
}

function FolderPicker({
  folders,
  value,
  onChange,
}: {
  folders: Folders
  value: string[]
  onChange: (folders: string[]) => void
}) {
  const { t } = useTranslation()
  const listed = folders.state === 'listed' ? folders.names : []
  // A folder of the source the server no longer lists stays shown, checked.
  const names = [...listed, ...value.filter((f) => !listed.includes(f))]
  return (
    <fieldset className="flex flex-col gap-1">
      <legend className="mb-1 font-medium">{t('settings.knowledge.emails.folders')}</legend>
      {folders.state === 'loading' && (
        <p className="text-muted-foreground">{t('settings.knowledge.emails.loadingFolders')}</p>
      )}
      {folders.state === 'failed' && (
        <p className="text-primary">
          <ErrorMessage error={folders.failure} />
        </p>
      )}
      <div className="flex max-h-40 flex-col gap-1 overflow-y-auto">
        {names.map((f) => (
          <label key={f} className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={value.includes(f)}
              onChange={(e) => {
                onChange(e.target.checked ? [...value, f] : value.filter((v) => v !== f))
              }}
            />
            {f}
          </label>
        ))}
      </div>
      <p className="text-[12px] text-muted-foreground">{t('settings.knowledge.emails.foldersHint')}</p>
    </fieldset>
  )
}

/** A field of senders, with the message of those the backend would refuse. */
function SendersField({
  label,
  value,
  invalid,
  onChange,
}: {
  label: string
  value: string
  invalid: string[]
  onChange: (value: string) => void
}) {
  const id = useId()
  const problem = invalid[0]
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={id} className="font-medium">
        {label}
      </label>
      <Input
        id={id}
        value={value}
        aria-invalid={problem !== undefined}
        aria-describedby={problem === undefined ? undefined : `${id}-error`}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      {problem !== undefined && (
        <p id={`${id}-error`} className="text-[12px] text-primary">
          <ErrorMessage
            error={{ code: 'knowledge.invalid_rule_value', params: { dimension: 'sender', value: problem } }}
          />
        </p>
      )}
    </div>
  )
}

/**
 * The since date; `bad` is a date partly typed (the input's badInput),
 * which must not pass for an empty field, that is for all the mail.
 */
function SinceField({
  value,
  bad,
  onChange,
}: {
  value: string
  bad: boolean
  onChange: (since: string, bad: boolean) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={id} className="font-medium">
        {t('settings.knowledge.emails.since')}
      </label>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          id={id}
          type="date"
          className="w-44"
          value={value}
          aria-invalid={bad}
          aria-describedby={bad ? `${id}-error` : undefined}
          onChange={(e) => {
            onChange(e.target.value, e.target.validity.badInput)
          }}
        />
        {SINCE_PRESETS.map((months) => (
          <Button
            key={months}
            type="button"
            size="sm"
            variant="secondary"
            onClick={() => {
              onChange(monthsBefore(new Date(), months), false)
            }}
          >
            {t('settings.knowledge.emails.preset', { count: months })}
          </Button>
        ))}
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            onChange('', false)
          }}
        >
          {t('settings.knowledge.emails.allMail')}
        </Button>
      </div>
      {bad && (
        <p id={`${id}-error`} role="alert" className="text-[12px] text-primary">
          {t('settings.knowledge.emails.sinceInvalid')}
        </p>
      )}
      <p className="text-[12px] text-muted-foreground">{t('settings.knowledge.emails.sinceHint')}</p>
    </div>
  )
}

/**
 * The "Add emails" dialog of a scope (ADR 0068): an account, its folders,
 * senders to include or exclude, a since date. When the content leaves
 * this computer, saving asks a confirmation that names where it goes;
 * nothing is saved until it is confirmed.
 */
export function EmailSourceDialog({ scope, editing, destinations, onClose, onSaved }: EmailSourceDialogProps) {
  const { t } = useTranslation()
  const [accounts, setAccounts] = useState<KnowledgeEmailAccountView[]>([])
  const [draft, setDraft] = useState<EmailDraft>(() =>
    editing === undefined ? newDraft(new Date()) : draftOf(editing),
  )
  const [checked, setChecked] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [failure, setFailure] = useState<unknown>(undefined)
  // A date partly typed: the field reads empty, yet it is not "all the mail".
  const [badSince, setBadSince] = useState(false)
  // A request in flight: the buttons that send it are disabled, and a second
  // click in the same tick is ignored.
  const [saving, setSaving] = useState(false)
  const inFlight = useRef(false)
  const pickHint = useId()
  const folders = useFolders(draft.account)

  // The contacts rules are offered while a contacts account is on (ADR 0081).
  const [people, setPeople] = useState(false)

  useEffect(() => {
    emailAccounts().then(setAccounts).catch(setFailure)
    contactAccounts()
      .then((a) => {
        setPeople(a.length > 0)
      })
      .catch(() => undefined)
  }, [])
  const showPeople = people || draft.people.include.length + draft.people.exclude.length > 0

  const invalid = checked ? invalidSenders(draft) : []
  const invalidIn = (field: 'include' | 'exclude') => invalid.filter((s) => senders(draft[field]).includes(s))

  const save = async () => {
    if (inFlight.current) {
      return
    }
    inFlight.current = true
    setSaving(true)
    setConfirming(false)
    setFailure(undefined)
    const next = sourceOf(draft)
    try {
      await (editing === undefined ? addEmailSource(scope, next) : replaceEmailSource(scope, editing, next))
    } catch (error: unknown) {
      setFailure(error)
      return
    } finally {
      inFlight.current = false
      setSaving(false)
    }
    onSaved()
  }

  const submit = () => {
    setChecked(true)
    if (invalidSenders(draft).length > 0 || badSince) {
      return
    }
    if (destinations.length > 0) {
      setConfirming(true)
      return
    }
    void save()
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          onClose()
        }
      }}
    >
      <DialogContent className="max-h-[90vh] gap-4 overflow-y-auto p-5">
        <DialogHeader>
          <DialogTitle>
            {editing === undefined
              ? t('settings.knowledge.emails.dialogTitle')
              : t('settings.knowledge.emails.editTitle', { account: editing.account })}
          </DialogTitle>
          <DialogDescription>{t('settings.knowledge.emails.description')}</DialogDescription>
        </DialogHeader>
        <AccountPicker
          accounts={accounts}
          value={draft.account}
          disabled={editing !== undefined}
          onChange={(account) => {
            setDraft({ ...draft, account, folders: [] })
          }}
        />
        {folders !== undefined && (
          <FolderPicker
            folders={folders}
            value={draft.folders}
            onChange={(f) => {
              setDraft({ ...draft, folders: f })
            }}
          />
        )}
        <SendersField
          label={t('settings.knowledge.emails.include')}
          value={draft.include}
          invalid={invalidIn('include')}
          onChange={(include) => {
            setDraft({ ...draft, include })
          }}
        />
        <SendersField
          label={t('settings.knowledge.emails.exclude')}
          value={draft.exclude}
          invalid={invalidIn('exclude')}
          onChange={(exclude) => {
            setDraft({ ...draft, exclude })
          }}
        />
        <p className="-mt-2 text-[12px] text-muted-foreground">{t('settings.knowledge.emails.sendersHint')}</p>
        {showPeople && (
          <>
            <ContactRulesField
              label={t('settings.knowledge.emails.contactsInclude')}
              rules={draft.people.include}
              onChange={(include) => {
                setDraft({ ...draft, people: { ...draft.people, include } })
              }}
            />
            <ContactRulesField
              label={t('settings.knowledge.emails.contactsExclude')}
              rules={draft.people.exclude}
              onChange={(exclude) => {
                setDraft({ ...draft, people: { ...draft.people, exclude } })
              }}
            />
            <p className="-mt-2 text-[12px] text-muted-foreground">{t('settings.knowledge.emails.contactsHint')}</p>
          </>
        )}
        <SinceField
          value={draft.since}
          bad={badSince}
          onChange={(since, bad) => {
            setBadSince(bad)
            setDraft({ ...draft, since })
          }}
        />
        {failure !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={failure} />
          </p>
        )}
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="secondary">{t('settings.knowledge.emails.cancel')}</Button>
          </DialogClose>
          <Button
            disabled={draft.account === '' || saving}
            aria-describedby={draft.account === '' ? pickHint : undefined}
            onClick={submit}
          >
            {t('settings.knowledge.emails.save')}
          </Button>
        </DialogFooter>
        {draft.account === '' && (
          <p id={pickHint} className="-mt-2 text-right text-[12px] text-muted-foreground">
            {t('settings.knowledge.emails.pickAccount')}
          </p>
        )}
        <Dialog open={confirming} onOpenChange={setConfirming}>
          <DialogContent role="alertdialog" className="gap-4 p-5">
            <DialogHeader>
              <DialogTitle>{t('settings.knowledge.emails.leavesTitle')}</DialogTitle>
            </DialogHeader>
            <DialogDescription asChild>
              <div className="flex flex-col gap-1 text-brand-800">
                {destinations.map(({ host, attachments }) => (
                  <p key={`${host}/${String(attachments)}`}>
                    {attachments
                      ? t('settings.knowledge.emails.leavesAttachments', { host })
                      : t('settings.knowledge.emails.leaves', { host })}
                  </p>
                ))}
              </div>
            </DialogDescription>
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="secondary">{t('settings.knowledge.emails.cancel')}</Button>
              </DialogClose>
              <Button disabled={saving} onClick={() => void save()}>
                {t('settings.knowledge.emails.confirm')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </DialogContent>
    </Dialog>
  )
}
