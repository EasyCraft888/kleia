import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import type { AccountView, ModuleView } from '../api/settings'
import { useAccounts } from '../model/useAccounts'
import { AccountForm, AccountKindIcon } from './AccountForm'

export interface AccountsSectionProps {
  module: ModuleView
  /** Called once an account was added, edited or removed. */
  onChanged: () => void
  /** The account whose edit dialog is open first (the "Reconnect" of an email source). */
  editAccount?: string
}

/** What a row shows besides the name: the account's address, if any. */
function address(account: AccountView): string {
  const config: unknown = account.config
  if (typeof config !== 'object' || config === null) {
    return ''
  }
  const values = config as Record<string, unknown>
  const shown = values['address'] ?? values['username']
  return typeof shown === 'string' ? shown : ''
}

/**
 * The accounts of a module (ADR 0019): listed, added, edited, tested and
 * removed. Removing asks for a confirmation that names the account.
 */
export function AccountsSection({ module, onChanged, editAccount }: AccountsSectionProps) {
  const { t, i18n } = useTranslation()
  const accounts = module.accounts ?? []
  // A module may name its accounts section and explain it (the calendar's
  // "sources"); the others keep "Accounts".
  const own = `modules.${module.id}.accounts`
  const tr = t as unknown as (key: string) => string
  const title = i18n.exists(`${own}.title`) ? tr(`${own}.title`) : t('settings.accounts.title')
  const hint = i18n.exists(`${own}.hint`) ? tr(`${own}.hint`) : undefined
  // What removing an account does differs by module (the contacts keep no mail).
  const removeConsequence = i18n.exists(`${own}.removeConsequence`)
    ? tr(`${own}.removeConsequence`)
    : t('settings.accounts.removeConsequence')
  // A row names its kind when the module's locale does (the sources of the
  // calendar and of the contacts are of many kinds).
  const kindLabel = (kind: string) => {
    const key = `modules.${module.id}.kinds.${kind}.label`
    return i18n.exists(key) ? tr(key) : undefined
  }
  const kinds = Object.fromEntries(
    Object.entries(module.accountKinds ?? {}).flatMap(([k, v]) => (v === undefined ? [] : [[k, v]])),
  )
  // Kinds of the module that a new account may take here: the others are
  // added elsewhere (Settings › Calendar turns on the calendar of an email
  // account), or not on this computer.
  const offered = Object.keys(kinds).some((k) => kinds[k]?.available !== false)
  const opened = accounts.find((a) => a.id === editAccount)
  const state = useAccounts(module.id, onChanged, opened === undefined ? undefined : { mode: 'edit', account: opened })
  const titleId = `accounts-${module.id}`

  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-2 border-t pt-4">
      <div className="flex items-center gap-2">
        <h3 id={titleId} className="text-[15px] font-semibold">
          {title}
        </h3>
        {offered && (
          <Button
            className="ml-auto"
            onClick={() => {
              state.setEditor({ mode: 'add' })
            }}
          >
            {t('settings.accounts.add')}
          </Button>
        )}
      </div>
      {hint !== undefined && <p className="text-[12px] text-muted-foreground">{hint}</p>}
      {state.failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={state.failure} />
        </p>
      )}
      {accounts.length === 0 ? (
        <p className="text-muted-foreground">{t('settings.accounts.empty')}</p>
      ) : (
        <ul className="flex flex-col rounded-md border">
          {accounts.map((a) => (
            <li key={a.id} className="flex items-center gap-3 border-b px-3 py-2 last:border-b-0">
              <AccountKindIcon kind={a.kind} />
              <span className="font-mono font-semibold">{a.id}</span>
              {kindLabel(a.kind) !== undefined && (
                <span className="shrink-0 text-[12px] text-muted-foreground">{kindLabel(a.kind)}</span>
              )}
              <span className="min-w-0 truncate text-muted-foreground">{address(a)}</span>
              {a.error !== undefined && a.error !== null && (
                <span className="text-[12px] text-primary">
                  <ErrorMessage error={a.error} />
                </span>
              )}
              <div className="ml-auto flex gap-2">
                <Button
                  size="sm"
                  onClick={() => {
                    state.setEditor({ mode: 'edit', account: a })
                  }}
                >
                  {t('settings.accounts.edit')}
                </Button>
                <Button
                  size="sm"
                  onClick={() => {
                    state.setRemoving(a.id)
                  }}
                >
                  {t('settings.accounts.remove')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}
      {state.editor !== undefined && (
        <AccountForm
          module={module.id}
          kinds={kinds}
          taken={accounts.map((a) => a.id)}
          {...(state.editor.mode === 'edit' ? { account: state.editor.account } : {})}
          onSave={state.save}
          onTest={state.test}
          onClose={() => {
            state.setEditor(undefined)
          }}
        />
      )}
      <Dialog
        open={state.removing !== undefined}
        onOpenChange={(open) => {
          if (!open) {
            state.setRemoving(undefined)
          }
        }}
      >
        <DialogContent role="alertdialog" className="gap-3 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.accounts.removeQuestion', { id: state.removing ?? '' })}</DialogTitle>
            <DialogDescription>{removeConsequence}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              onClick={() => {
                state.setRemoving(undefined)
              }}
            >
              {t('settings.accounts.cancel')}
            </Button>
            <Button variant="destructive" onClick={() => void state.remove()}>
              {t('settings.accounts.remove')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}
