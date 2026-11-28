import { Contact, Pencil, Plus, Trash2 } from 'lucide-react'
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
import {
  addContactSource,
  contactAccounts,
  contactGroups,
  removeContactSource,
  replaceContactSource,
  type EmailSource,
  type KnowledgeContactAccountView,
  type KnowledgeContactPickView,
  type KnowledgeScopeView,
  type KnowledgeView,
  type Rule,
} from '../api/knowledge'
import { emailDestinations } from '../model/emailSource'
import { AccountState } from './EmailSources'

type Run = (action: () => Promise<unknown>) => Promise<boolean>

/** The provider name of the Kleia toolkit (ADR 0065). */
const TOOLKIT = 'kleia_toolkit'

/** The groups of an account: loading, listed, or its failure. */
type Groups =
  { state: 'loading' } | { state: 'listed'; groups: KnowledgeContactPickView[] } | { state: 'failed'; failure: unknown }

function useGroups(account: string): Groups | undefined {
  const [answer, setAnswer] = useState<{ account: string; groups: Groups } | undefined>(undefined)
  useEffect(() => {
    if (account === '') {
      return
    }
    let current = true
    contactGroups(account)
      .then((groups) => {
        if (current) {
          setAnswer({ account, groups: { state: 'listed', groups } })
        }
      })
      .catch((failure: unknown) => {
        if (current) {
          setAnswer({ account, groups: { state: 'failed', failure } })
        }
      })
    return () => {
      current = false
    }
  }, [account])
  if (account === '') {
    return undefined
  }
  return answer?.account === account ? answer.groups : { state: 'loading' }
}

/** The group references of the rules on one side. */
const groupsOf = (rules: Rule[]) => rules.filter((r) => r.dimension === 'group').map((r) => r.value)

/** The groups to include or to leave out: those listed, and those of the source no longer listed. */
function GroupPicker({
  legend,
  groups,
  value,
  onChange,
}: {
  legend: string
  groups: KnowledgeContactPickView[]
  value: string[]
  onChange: (refs: string[]) => void
}) {
  const names = [
    ...groups.map((g) => ({ ref: g.ref, name: g.name })),
    ...value.filter((v) => !groups.some((g) => g.ref === v)).map((ref) => ({ ref, name: ref })),
  ]
  return (
    <fieldset className="flex flex-col gap-1">
      <legend className="mb-1 font-medium">{legend}</legend>
      <div className="flex max-h-40 flex-col gap-1 overflow-y-auto">
        {names.map((g) => (
          <label key={g.ref} className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={value.includes(g.ref)}
              onChange={(e) => {
                onChange(e.target.checked ? [...value, g.ref] : value.filter((v) => v !== g.ref))
              }}
            />
            {g.name}
          </label>
        ))}
      </div>
    </fieldset>
  )
}

/**
 * The "Add contacts" dialog of a scope (ADR 0081): a contacts account, and
 * the groups to include or to leave out. When the content leaves this
 * computer, saving asks a confirmation that names where it goes.
 */
export function ContactSourceDialog({
  scope,
  editing,
  destinations,
  onClose,
  onSaved,
}: {
  scope: string
  editing?: EmailSource
  destinations: string[]
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  // undefined until the accounts are read: "no account" is only said once known.
  const [accounts, setAccounts] = useState<KnowledgeContactAccountView[] | undefined>(undefined)
  const [account, setAccount] = useState(editing?.account ?? '')
  const [include, setInclude] = useState(groupsOf(editing?.include ?? []))
  const [exclude, setExclude] = useState(groupsOf(editing?.exclude ?? []))
  const [confirming, setConfirming] = useState(false)
  const [failure, setFailure] = useState<unknown>(undefined)
  const [saving, setSaving] = useState(false)
  const inFlight = useRef(false)
  const name = useId()
  const groups = useGroups(account)

  useEffect(() => {
    contactAccounts().then(setAccounts).catch(setFailure)
  }, [])

  const save = async () => {
    if (inFlight.current) {
      return
    }
    inFlight.current = true
    setSaving(true)
    setConfirming(false)
    setFailure(undefined)
    const rules = (refs: string[]) => refs.map((value) => ({ dimension: 'group', value }))
    // The rules on other dimensions are kept as they are.
    const others = (rules: Rule[] | undefined) => (rules ?? []).filter((r) => r.dimension !== 'group')
    const next: EmailSource = {
      account,
      include: [...rules(include), ...others(editing?.include)],
      exclude: [...rules(exclude), ...others(editing?.exclude)],
    }
    try {
      await (editing === undefined ? addContactSource(scope, next) : replaceContactSource(scope, editing, next))
    } catch (error: unknown) {
      setFailure(error)
      return
    } finally {
      inFlight.current = false
      setSaving(false)
    }
    onSaved()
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
              ? t('settings.knowledge.contacts.dialogTitle')
              : t('settings.knowledge.contacts.editTitle', { account: editing.account })}
          </DialogTitle>
          <DialogDescription>{t('settings.knowledge.contacts.description')}</DialogDescription>
        </DialogHeader>
        <fieldset className="flex flex-col gap-1">
          <legend className="mb-1 font-medium">{t('settings.knowledge.contacts.account')}</legend>
          {accounts?.length === 0 && (
            <p className="text-muted-foreground">{t('settings.knowledge.contacts.noAccount')}</p>
          )}
          {accounts?.map((a) => (
            <label key={a.id} className="flex items-center gap-2">
              <input
                type="radio"
                name={`${name}-account`}
                checked={account === a.id}
                disabled={editing !== undefined}
                onChange={() => {
                  setAccount(a.id)
                  setInclude([])
                  setExclude([])
                }}
              />
              <span className="font-mono">{a.id}</span>
            </label>
          ))}
        </fieldset>
        {groups?.state === 'loading' && (
          <p className="text-muted-foreground">{t('settings.knowledge.contacts.loadingGroups')}</p>
        )}
        {groups?.state === 'failed' && (
          <p className="text-primary">
            <ErrorMessage error={groups.failure} />
          </p>
        )}
        {groups !== undefined && (
          <>
            <GroupPicker
              legend={t('settings.knowledge.contacts.include')}
              groups={groups.state === 'listed' ? groups.groups : []}
              value={include}
              onChange={setInclude}
            />
            <GroupPicker
              legend={t('settings.knowledge.contacts.exclude')}
              groups={groups.state === 'listed' ? groups.groups : []}
              value={exclude}
              onChange={setExclude}
            />
            <p className="text-[12px] text-muted-foreground">{t('settings.knowledge.contacts.groupsHint')}</p>
          </>
        )}
        {failure !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={failure} />
          </p>
        )}
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="secondary">{t('settings.knowledge.contacts.cancel')}</Button>
          </DialogClose>
          <Button
            disabled={account === '' || saving}
            onClick={() => {
              if (destinations.length > 0) {
                setConfirming(true)
              } else {
                void save()
              }
            }}
          >
            {t('settings.knowledge.contacts.save')}
          </Button>
        </DialogFooter>
        <Dialog open={confirming} onOpenChange={setConfirming}>
          <DialogContent role="alertdialog" className="gap-4 p-5">
            <DialogHeader>
              <DialogTitle>{t('settings.knowledge.contacts.leavesTitle')}</DialogTitle>
            </DialogHeader>
            <DialogDescription asChild>
              <div className="flex flex-col gap-1 text-brand-800">
                {destinations.map((host) => (
                  <p key={host}>{t('settings.knowledge.contacts.leaves', { host })}</p>
                ))}
              </div>
            </DialogDescription>
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="secondary">{t('settings.knowledge.contacts.cancel')}</Button>
              </DialogClose>
              <Button disabled={saving} onClick={() => void save()}>
                {t('settings.knowledge.contacts.confirm')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </DialogContent>
    </Dialog>
  )
}

/** What a contact source keeps: every contact, or its groups, minus those it leaves out. */
function Kept({ source }: { source: EmailSource }) {
  const { t } = useTranslation()
  const groups = useGroups(source.account)
  const listed = groups?.state === 'listed' ? groups.groups : []
  const named = (refs: string[]) => refs.map((ref) => listed.find((g) => g.ref === ref)?.name ?? ref).join(', ')
  const include = groupsOf(source.include)
  const exclude = groupsOf(source.exclude)
  return (
    <>
      {include.length === 0 ? t('settings.knowledge.contacts.everyContact') : named(include)}
      {exclude.length > 0 && ` · ${t('settings.knowledge.contacts.without', { groups: named(exclude) })}`}
    </>
  )
}

/** The dialog open: adding a source, or editing one. */
type Editor = { mode: 'add' } | { mode: 'edit'; source: EmailSource }

/** The hosts the indexed contacts leave for: the remote embedder, the untrusted remote store. */
function useDestinations(view: KnowledgeView): string[] {
  const { t } = useTranslation()
  const name = (id: string) => (id === TOOLKIT ? t('settings.knowledge.embedder.toolkit') : id)
  return emailDestinations(view, name).map((d) => d.host)
}

/** The contact sources of a scope (ADR 0081), each with the progress of its account. */
export function ContactSources({ view, scope, run }: { view: KnowledgeView; scope: KnowledgeScopeView; run: Run }) {
  const { t } = useTranslation()
  const [editor, setEditor] = useState<Editor | undefined>(undefined)
  const destinations = useDestinations(view)
  const sources: EmailSource[] = (scope.contacts ?? []).map((c) => ({
    account: c.account,
    include: c.include ?? [],
    exclude: c.exclude ?? [],
  }))
  if (sources.length === 0) {
    return null
  }
  return (
    <>
      <h5 className="text-[12px] font-medium text-muted-foreground">{t('settings.knowledge.contacts.title')}</h5>
      <ul className="flex flex-col gap-1">
        {sources.map((s) => (
          <li
            key={`${s.account}/${JSON.stringify(s)}`}
            className="flex flex-col gap-1 rounded-md border bg-card px-3 py-1.5"
          >
            <div className="flex items-center gap-2">
              <Contact aria-hidden className="size-4 text-muted-foreground" />
              <span className="font-mono text-[12px]">{s.account}</span>
              <span className="flex-1 truncate text-[12px] text-muted-foreground">
                <Kept source={s} />
              </span>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t('settings.knowledge.contacts.edit', { account: s.account })}
                onClick={() => {
                  setEditor({ mode: 'edit', source: s })
                }}
              >
                <Pencil aria-hidden className="size-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t('settings.knowledge.contacts.remove', { account: s.account })}
                onClick={() => {
                  void run(() => removeContactSource(scope.id, s))
                }}
              >
                <Trash2 aria-hidden className="size-3.5" />
              </Button>
            </div>
            <AccountState view={view} account={s.account} kind="contact" onReconnect={undefined} />
          </li>
        ))}
      </ul>
      {editor !== undefined && (
        <ContactSourceDialog
          scope={scope.id}
          {...(editor.mode === 'edit' ? { editing: editor.source } : {})}
          destinations={destinations}
          onClose={() => {
            setEditor(undefined)
          }}
          onSaved={() => {
            setEditor(undefined)
            void run(() => Promise.resolve())
          }}
        />
      )}
    </>
  )
}

/** "Add contacts" to a scope. */
export function AddContacts({ view, scope, run }: { view: KnowledgeView; scope: KnowledgeScopeView; run: Run }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const destinations = useDestinations(view)
  return (
    <>
      <Button
        variant="secondary"
        onClick={() => {
          setOpen(true)
        }}
      >
        <Plus aria-hidden className="size-4" />
        {t('settings.knowledge.contacts.add')}
      </Button>
      {open && (
        <ContactSourceDialog
          scope={scope.id}
          destinations={destinations}
          onClose={() => {
            setOpen(false)
          }}
          onSaved={() => {
            setOpen(false)
            void run(() => Promise.resolve())
          }}
        />
      )}
    </>
  )
}
