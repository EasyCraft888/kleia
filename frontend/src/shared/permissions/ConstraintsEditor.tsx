import { FolderOpen, Plus, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Checkbox } from '@/shared/ui/checkbox'
import { Input } from '@/shared/ui/input'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import {
  entries,
  folderWithin,
  hasEntries,
  isRecipient,
  kindsOf,
  offeredAccounts,
  outsideOf,
  recipientWithin,
  withEntries,
  type ConstraintKind,
  type Constraints,
} from './constraints'

type Problem = 'folderOutside' | 'recipientInvalid' | 'recipientOutside'

export interface ConstraintsEditorProps {
  /** The rule's pattern or tool. */
  pattern: string
  /** The rule's level: an "Ask" rule can only refuse outside its constraints. */
  level: string
  /** The kinds the rule's tools declare (backend), the only ones offered. */
  kinds: readonly string[] | null | undefined
  /** A tool of the rule does not declare every one of kinds. */
  partial?: boolean | undefined
  value: Constraints | null | undefined
  /** The user's constraints a conversation stays within; absent: none. */
  ceiling?: Constraints | null | undefined
  /** The configured email accounts. */
  accounts: readonly string[]
  /** Opens the native folder picker: "" when the user cancels. */
  pickFolder: () => Promise<string>
  /** Saves the constraints (null removes them): false when refused. */
  onChange: (next: Constraints | null) => Promise<boolean>
  /** Shows a failure of the folder picker. */
  onError: (error: unknown) => void
}

const keyOf = (c: Constraints | null | undefined) => JSON.stringify(c ?? null)

/**
 * The constraints of one rule (ADR 0079): the folders, accounts and
 * recipients it bounds, of the kinds its tools declare, and the level of a
 * call outside them. Under a ceiling, only values within the ceiling's
 * constraints are offered. Edits build on a local draft, one save at a
 * time, so fast edits never build on a value not reloaded yet.
 */
export function ConstraintsEditor({
  pattern,
  level,
  kinds,
  partial,
  value,
  ceiling,
  accounts,
  pickFolder,
  onChange,
  onError,
}: ConstraintsEditorProps) {
  const { t } = useTranslation()
  const [recipient, setRecipient] = useState('')
  const [problem, setProblem] = useState<Problem | undefined>(undefined)
  const [draft, setDraft] = useState(value)
  const [busy, setBusy] = useState(false)
  // The draft follows the saved value whenever it changes (a reload).
  const key = keyOf(value)
  const [synced, setSynced] = useState(key)
  if (synced !== key) {
    setSynced(key)
    setDraft(value)
  }
  const shown = kindsOf(kinds)

  const save = (next: Constraints | null) => {
    setProblem(undefined)
    setDraft(next)
    setBusy(true)
    void onChange(next)
      .then((ok) => {
        if (!ok) {
          setDraft(value)
        }
      })
      .finally(() => {
        setBusy(false)
      })
  }
  const set = (kind: ConstraintKind, list: string[]) => {
    save(withEntries(draft, kind, list))
  }
  const add = (kind: ConstraintKind, entry: string) => {
    const list = entries(draft, kind)
    if (!list.some((e) => e.toLowerCase() === entry.toLowerCase())) {
      set(kind, [...list, entry])
    }
  }
  const chooseFolder = () => {
    pickFolder()
      .then((folder) => {
        if (folder === '') {
          return
        }
        if (!folderWithin(folder, ceiling)) {
          setProblem('folderOutside')
          return
        }
        add('folders', folder)
      })
      .catch(onError)
  }
  const addRecipient = () => {
    const entry = recipient.trim()
    if (!isRecipient(entry)) {
      setProblem('recipientInvalid')
      return
    }
    if (!recipientWithin(entry, ceiling)) {
      setProblem('recipientOutside')
      return
    }
    add('recipients', entry)
    setRecipient('')
  }

  const list = (kind: ConstraintKind) => (
    <ul className="flex flex-wrap gap-1">
      {entries(draft, kind).map((entry) => (
        <li key={entry} className="flex items-center gap-1 rounded-md border bg-card py-0.5 pr-0.5 pl-2">
          <code className="font-mono text-[12px]">{entry}</code>
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={busy}
            aria-label={t('constraints.remove', { value: entry })}
            onClick={() => {
              set(
                kind,
                entries(draft, kind).filter((e) => e !== entry),
              )
            }}
          >
            <X aria-hidden className="size-3" />
          </Button>
        </li>
      ))}
    </ul>
  )
  const ceilingLine = (kind: ConstraintKind) => {
    const allowed = entries(ceiling, kind)
    return (
      allowed.length > 0 && (
        <p className="text-[12px] text-muted-foreground">{t('constraints.ceiling', { list: allowed.join(', ') })}</p>
      )
    )
  }
  const offered = [...new Set([...offeredAccounts(accounts, ceiling), ...entries(draft, 'accounts')])]
  // An "Ask" rule already asks: outside its constraints it can only refuse.
  const outsideLevels = level === 'confirm' ? (['forbidden'] as const) : (['confirm', 'forbidden'] as const)

  return (
    <div role="group" aria-label={t('constraints.editor', { pattern })} className="flex flex-col gap-3 text-[13px]">
      <p className="text-[12px] text-muted-foreground">{t('constraints.description')}</p>
      {partial === true && <p className="text-[12px] text-muted-foreground">{t('constraints.partial')}</p>}
      {shown.includes('folders') && (
        <div role="group" aria-label={t('constraints.folders.label')} className="flex flex-col gap-1">
          <span className="font-medium">{t('constraints.folders.label')}</span>
          {ceilingLine('folders')}
          {list('folders')}
          <div>
            <Button size="sm" disabled={busy} onClick={chooseFolder}>
              <FolderOpen aria-hidden className="size-3.5" />
              {t('constraints.folders.choose')}
            </Button>
          </div>
        </div>
      )}
      {shown.includes('accounts') && (
        <div role="group" aria-label={t('constraints.accounts.label')} className="flex flex-col gap-1">
          <span className="font-medium">{t('constraints.accounts.label')}</span>
          {offered.length === 0 && (
            <p className="text-[12px] text-muted-foreground">{t('constraints.accounts.none')}</p>
          )}
          <ul className="flex flex-wrap gap-x-3 gap-y-1">
            {offered.map((account) => (
              <li key={account} className="flex items-center gap-1.5">
                <Checkbox
                  aria-label={t('constraints.accounts.account', { account })}
                  disabled={busy}
                  checked={entries(draft, 'accounts').includes(account)}
                  onCheckedChange={(checked) => {
                    const rest = entries(draft, 'accounts').filter((a) => a !== account)
                    set('accounts', checked === true ? [...rest, account] : rest)
                  }}
                />
                <code className="font-mono text-[12px]">{account}</code>
              </li>
            ))}
          </ul>
        </div>
      )}
      {shown.includes('recipients') && (
        <div role="group" aria-label={t('constraints.recipients.label')} className="flex flex-col gap-1">
          <span className="font-medium">{t('constraints.recipients.label')}</span>
          {ceilingLine('recipients')}
          {list('recipients')}
          <form
            className="flex items-center gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              if (!busy) {
                addRecipient()
              }
            }}
          >
            <Input
              aria-label={t('constraints.recipients.new')}
              placeholder={t('constraints.recipients.placeholder')}
              className="h-7 max-w-xs font-mono text-[12px]"
              value={recipient}
              onChange={(e) => {
                setRecipient(e.target.value)
              }}
            />
            <Button size="sm" type="submit" disabled={busy || recipient.trim() === ''}>
              <Plus aria-hidden className="size-3.5" />
              {t('constraints.recipients.add')}
            </Button>
          </form>
        </div>
      )}
      {problem !== undefined && (
        <p role="alert" className="text-[12px] text-destructive">
          {t(`constraints.problem.${problem}`)}
        </p>
      )}
      {hasEntries(draft) && (
        <div className="flex flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2">
            <span>{t('constraints.outside.label')}</span>
            <ToggleGroup
              type="single"
              aria-label={t('constraints.outside.label')}
              value={outsideOf(draft)}
              disabled={busy}
              onValueChange={(outside) => {
                if (draft !== null && draft !== undefined) {
                  // Unselecting the only level of an "Ask" rule asks again.
                  save({ ...draft, outside: outside === '' ? 'confirm' : outside })
                }
              }}
            >
              {outsideLevels.map((l) => (
                <ToggleGroupItem key={l} value={l}>
                  {t(`constraints.outside.${l}`)}
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
          </div>
          {level === 'confirm' && (
            <p className="text-[12px] text-muted-foreground">{t('constraints.outside.askRule')}</p>
          )}
        </div>
      )}
    </div>
  )
}
