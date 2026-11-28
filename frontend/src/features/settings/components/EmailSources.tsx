import { Mail, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import {
  CONTACT_UNRESOLVED,
  removeEmailSource,
  type EmailSource,
  type KnowledgeScopeView,
  type KnowledgeView,
} from '../api/knowledge'
import { attachmentModules, emailDestinations } from '../model/emailSource'
import { useDocuments } from '../model/useDocuments'
import { EmailSourceDialog } from './EmailSourceDialog'

/** The provider name of the Kleia toolkit (ADR 0065). */
const TOOLKIT = 'kleia_toolkit'

/**
 * The progress of an account in the pass, with the attachments it skipped
 * (E24-6), or its failure (E24-3); then the rules of its sources naming a
 * contact or a group that no longer resolve (E28-6).
 */
export function AccountState({
  view,
  account,
  kind = 'email',
  onReconnect,
}: {
  view: KnowledgeView
  account: string
  kind?: string
  onReconnect: ((account: string) => void) | undefined
}) {
  const unresolved = (view.progress.failures ?? []).filter(
    (f) => f.kind === kind && f.account === account && f.code === CONTACT_UNRESOLVED,
  )
  return (
    <>
      <Progress view={view} account={account} kind={kind} onReconnect={onReconnect} />
      {unresolved.length > 0 && (
        <p className="text-[12px] text-primary">
          <ErrorMessage error={{ code: CONTACT_UNRESOLVED, params: { account, count: String(unresolved.length) } }} />
        </p>
      )}
    </>
  )
}

function Progress({
  view,
  account,
  kind,
  onReconnect,
}: {
  view: KnowledgeView
  account: string
  kind: string
  onReconnect: ((account: string) => void) | undefined
}) {
  const { t, i18n } = useTranslation()
  const number = (n: number) => new Intl.NumberFormat(i18n.language).format(n)
  const failure = (view.progress.failures ?? []).find(
    (f) => f.kind === kind && f.account === account && f.code !== CONTACT_UNRESOLVED,
  )
  if (failure !== undefined) {
    return (
      <div className="flex items-center gap-2 text-[12px] text-primary">
        <ErrorMessage error={{ code: failure.code, params: { account } }} />
        {onReconnect !== undefined && (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              onReconnect(account)
            }}
          >
            {t('settings.knowledge.emails.reconnect')}
          </Button>
        )}
      </div>
    )
  }
  const progress = (view.progress.accounts ?? []).find((p) => p.kind === kind && p.account === account)
  if (progress === undefined) {
    return null
  }
  if (kind === 'contact') {
    return (
      <span className="text-[12px] text-muted-foreground">
        {progress.total > 0
          ? t('settings.knowledge.contacts.progress', { done: number(progress.done), total: number(progress.total) })
          : t('settings.knowledge.contacts.done', { count: progress.done, formatted: number(progress.done) })}
      </span>
    )
  }
  const skipped = progress.skipped ?? 0
  return (
    <span className="text-[12px] text-muted-foreground">
      {progress.total > 0
        ? t('settings.knowledge.emails.progress', { done: number(progress.done), total: number(progress.total) })
        : t('settings.knowledge.emails.done', { count: progress.done, formatted: number(progress.done) })}
      {skipped > 0 && ` ${t('settings.knowledge.emails.skipped', { count: skipped, formatted: number(skipped) })}`}
    </span>
  )
}

/** What a source keeps: its folders (none is every one) and its since date. */
function kept(source: EmailSource): { folders: string; since: string | undefined } {
  return {
    folders: source.include
      .filter((r) => r.dimension === 'folder')
      .map((r) => r.value)
      .join(', '),
    since: source.include.find((r) => r.dimension === 'since')?.value,
  }
}

function Kept({ source }: { source: EmailSource }) {
  const { t } = useTranslation()
  const { folders, since } = kept(source)
  return (
    <>
      {folders === '' ? t('settings.knowledge.emails.everyFolder') : folders}
      {since !== undefined && ` · ${t('settings.knowledge.emails.sinceDate', { date: since })}`}
    </>
  )
}

/** The dialog open: adding a source, or editing one. */
type Editor = { mode: 'add' } | { mode: 'edit'; source: EmailSource }

/**
 * The email sources of a scope (ADR 0068), each with the progress of its
 * account, then the scope's add buttons: `children`, and "Add emails".
 */
export function EmailSources({
  view,
  scope,
  run,
  onReconnect,
  children,
}: {
  view: KnowledgeView
  scope: KnowledgeScopeView
  /** Runs an action then reloads the section; its error, if any, is shown with it. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
  onReconnect: ((account: string) => void) | undefined
  children: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const [editor, setEditor] = useState<Editor | undefined>(undefined)
  // The routes of document analysis: a remote module there reads the
  // attachments of the indexed emails (E24-6).
  const documents = useDocuments().view
  const sources: EmailSource[] = (scope.emails ?? []).map((e) => ({
    account: e.account,
    include: e.include ?? [],
    exclude: e.exclude ?? [],
  }))
  const name = (id: string) => (id === TOOLKIT ? t('settings.knowledge.embedder.toolkit') : id)
  const moduleName = (id: string) => {
    const key = `documents.modules.${id}`
    return i18n.exists(key) ? (t as unknown as (k: string) => string)(key) : id
  }
  return (
    <>
      {sources.length > 0 && (
        <>
          <h5 className="text-[12px] font-medium text-muted-foreground">{t('settings.knowledge.emails.title')}</h5>
          <ul className="flex flex-col gap-1">
            {sources.map((s) => (
              <li
                key={`${s.account}/${JSON.stringify(s)}`}
                className="flex flex-col gap-1 rounded-md border bg-card px-3 py-1.5"
              >
                <div className="flex items-center gap-2">
                  <Mail aria-hidden className="size-4 text-muted-foreground" />
                  <span className="font-mono text-[12px]">{s.account}</span>
                  <span className="flex-1 truncate text-[12px] text-muted-foreground">
                    <Kept source={s} />
                  </span>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t('settings.knowledge.emails.edit', { account: s.account })}
                    onClick={() => {
                      setEditor({ mode: 'edit', source: s })
                    }}
                  >
                    <Pencil aria-hidden className="size-3.5" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t('settings.knowledge.emails.remove', { account: s.account })}
                    onClick={() => {
                      void run(() => removeEmailSource(scope.id, s))
                    }}
                  >
                    <Trash2 aria-hidden className="size-3.5" />
                  </Button>
                </div>
                <AccountState view={view} account={s.account} onReconnect={onReconnect} />
              </li>
            ))}
          </ul>
        </>
      )}
      <div className="flex flex-wrap gap-2">
        {children}
        <Button
          variant="secondary"
          onClick={() => {
            setEditor({ mode: 'add' })
          }}
        >
          <Plus aria-hidden className="size-4" />
          {t('settings.knowledge.emails.add')}
        </Button>
      </div>
      {editor !== undefined && (
        <EmailSourceDialog
          scope={scope.id}
          {...(editor.mode === 'edit' ? { editing: editor.source } : {})}
          destinations={emailDestinations(view, name, attachmentModules(documents).map(moduleName))}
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
