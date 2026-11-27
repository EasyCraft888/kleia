import {
  Brain,
  File,
  Folder,
  FolderMinus,
  FolderX,
  MessagesSquare,
  NotebookPen,
  Pencil,
  Plus,
  Trash2,
  Undo2,
  type LucideIcon,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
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
  addScopeKind,
  addScopeSources,
  chooseSources,
  createScope,
  deleteScope,
  excludePaths,
  includePath,
  removeScopeKind,
  removeScopeSource,
  renameScope,
  type KnowledgeScopeView,
  type KnowledgeSourceView,
  type KnowledgeView,
} from '../api/knowledge'
import { CONVERSATIONS, leavesFor, MEMORY, NOTES } from '../model/kleiaContent'
import { TOOLKIT } from '../model/setupChoices'
import { AddContacts, ContactSources } from './ContactSources'
import { EmailSources } from './EmailSources'

type Run = (action: () => Promise<unknown>) => Promise<boolean>

/**
 * The kinds of Kleia's own content a scope can include, with no reference
 * and no rule (ADR 0066): the notes (E25-3), the conversations (E25-4).
 */
const KLEIA_KINDS: readonly { kind: string; keys: 'notes' | 'conversations' | 'memory'; Icon: LucideIcon }[] = [
  { kind: NOTES, keys: 'notes', Icon: NotebookPen },
  { kind: CONVERSATIONS, keys: 'conversations', Icon: MessagesSquare },
  { kind: MEMORY, keys: 'memory', Icon: Brain },
]
type KleiaKind = (typeof KLEIA_KINDS)[number]

/** Kleia's own content in a scope: no reference, no rule. */
function KindSource({
  scope,
  source,
  of,
  run,
}: {
  scope: KnowledgeScopeView
  source: KnowledgeSourceView
  of: KleiaKind
  run: Run
}) {
  const { t } = useTranslation()
  const label = t(`settings.knowledge.${of.keys}.label`)
  return (
    <li className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5">
      <of.Icon aria-hidden className="size-4 text-muted-foreground" />
      <span className="flex-1 truncate text-[12px]">{label}</span>
      <span className="text-[12px] text-muted-foreground">
        {t('settings.knowledge.indexed', {
          files: t(`settings.knowledge.${of.keys}.count`, { count: source.files }),
          passages: t('settings.knowledge.passages', { count: source.chunks }),
        })}
      </span>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t('settings.knowledge.remove', { path: label })}
        onClick={() => {
          void run(() => removeScopeKind(scope.id, of.kind))
        }}
      >
        <Trash2 aria-hidden className="size-3.5" />
      </Button>
    </li>
  )
}

/** A file or folder of a scope, its state and what it leaves out. */
function Source({ scope, source, run }: { scope: KnowledgeScopeView; source: KnowledgeSourceView; run: Run }) {
  const { t } = useTranslation()
  const kleia = KLEIA_KINDS.find((k) => k.kind === source.kind)
  if (kleia) {
    return <KindSource scope={scope} source={source} of={kleia} run={run} />
  }
  const Icon = source.kind === 'folder' ? Folder : source.kind === 'file' ? File : FolderX
  const excluded = source.excluded ?? []
  return (
    <li className="flex flex-col gap-1 rounded-md border bg-card px-3 py-1.5">
      <div className="flex items-center gap-2">
        <Icon aria-hidden className="size-4 text-muted-foreground" />
        <code className="flex-1 truncate font-mono text-[12px]">{source.path}</code>
        <span className="text-[12px] text-muted-foreground">
          {source.kind === 'missing'
            ? t('settings.knowledge.missing')
            : t('settings.knowledge.indexed', {
                files: t('settings.knowledge.files', { count: source.files }),
                passages: t('settings.knowledge.passages', { count: source.chunks }),
              })}
        </span>
        {source.kind === 'folder' && (
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t('settings.knowledge.scopes.exclude', { path: source.path })}
            onClick={() => {
              void run(async () => {
                const picked = await chooseSources()
                if (picked.length > 0) {
                  await excludePaths(scope.id, source.path, picked)
                }
              })
            }}
          >
            <FolderMinus aria-hidden className="size-3.5" />
          </Button>
        )}
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('settings.knowledge.remove', { path: source.path })}
          onClick={() => {
            void run(() => removeScopeSource(scope.id, source.path))
          }}
        >
          <Trash2 aria-hidden className="size-3.5" />
        </Button>
      </div>
      {excluded.length > 0 && (
        <ul className="ml-6 flex flex-col gap-0.5">
          {excluded.map((path) => (
            <li key={path} className="flex items-center gap-2 text-[12px] text-muted-foreground">
              <span className="flex-1 truncate">{t('settings.knowledge.scopes.excluded', { path })}</span>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t('settings.knowledge.scopes.include', { path })}
                onClick={() => {
                  void run(() => includePath(scope.id, source.path, path))
                }}
              >
                <Undo2 aria-hidden className="size-3.5" />
              </Button>
            </li>
          ))}
        </ul>
      )}
    </li>
  )
}

/** The name of a scope, renamed in place. */
function ScopeName({ scope, run }: { scope: KnowledgeScopeView; run: Run }) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<string | undefined>(undefined)
  if (draft === undefined) {
    return (
      <div className="flex items-center gap-2">
        <h4 id={`scope-${scope.id}`} className="font-medium">
          {scope.name}
        </h4>
        {scope.default && <Badge variant="outline">{t('settings.knowledge.scopes.default')}</Badge>}
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('settings.knowledge.scopes.rename', { name: scope.name })}
          onClick={() => {
            setDraft(scope.name)
          }}
        >
          <Pencil aria-hidden className="size-3.5" />
        </Button>
      </div>
    )
  }
  return (
    <form
      className="flex items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        void run(() => renameScope(scope.id, draft)).then((ok) => {
          if (ok) {
            setDraft(undefined)
          }
        })
      }}
    >
      <h4 id={`scope-${scope.id}`} className="sr-only">
        {scope.name}
      </h4>
      <Input
        aria-label={t('settings.knowledge.scopes.newName', { name: scope.name })}
        className="h-8 max-w-64"
        value={draft}
        onChange={(e) => {
          setDraft(e.target.value)
        }}
      />
      <Button type="submit" size="sm">
        {t('settings.knowledge.scopes.save')}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => {
          setDraft(undefined)
        }}
      >
        {t('settings.knowledge.scopes.cancel')}
      </Button>
    </form>
  )
}

/**
 * "Add the notes", "Add the conversations" to a scope: at once while they
 * stay on this computer; otherwise after a confirmation naming where they
 * go (ADR 0066).
 */
function AddKind({
  scope,
  of,
  leaves,
  run,
}: {
  scope: KnowledgeScopeView
  of: KleiaKind
  leaves: string | undefined
  run: Run
}) {
  const { t } = useTranslation()
  const [confirming, setConfirming] = useState(false)
  const add = () => {
    void run(() => addScopeKind(scope.id, of.kind))
  }
  return (
    <>
      <Button
        variant="secondary"
        onClick={() => {
          if (leaves === undefined) {
            add()
          } else {
            setConfirming(true)
          }
        }}
      >
        <Plus aria-hidden className="size-4" />
        {t(`settings.knowledge.${of.keys}.add`)}
      </Button>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t(`settings.knowledge.${of.keys}.confirmTitle`)}</DialogTitle>
            <DialogDescription>
              {t(`settings.knowledge.${of.keys}.leaves`, {
                host: leaves === TOOLKIT ? t('settings.knowledge.embedder.toolkit') : leaves,
              })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">{t(`settings.knowledge.${of.keys}.cancel`)}</Button>
            </DialogClose>
            <Button
              onClick={() => {
                setConfirming(false)
                add()
              }}
            >
              {t(`settings.knowledge.${of.keys}.confirm`)}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

/** Opens an email account in Settings › Emails, to sign in again. */
type Reconnect = ((account: string) => void) | undefined

/** A scope: its name, its sources by kind, and its actions. */
function Scope({
  view,
  scope,
  leaves,
  run,
  onReconnect,
}: {
  view: KnowledgeView
  scope: KnowledgeScopeView
  leaves: string | undefined
  run: Run
  onReconnect: Reconnect
}) {
  const { t } = useTranslation()
  const sources = scope.sources ?? []
  return (
    <article aria-labelledby={`scope-${scope.id}`} className="flex flex-col gap-2 rounded-lg border p-3">
      <div className="flex items-start justify-between gap-2">
        <ScopeName scope={scope} run={run} />
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={scope.default}
          aria-label={t('settings.knowledge.scopes.delete', { name: scope.name })}
          onClick={() => {
            void run(() => deleteScope(scope.id))
          }}
        >
          <Trash2 aria-hidden className="size-3.5" />
        </Button>
      </div>
      {scope.default && (
        <p className="text-[12px] text-muted-foreground">{t('settings.knowledge.scopes.defaultHint')}</p>
      )}
      {/* Kinds whose module is not there yet (events…) are not offered. */}
      <h5 className="text-[12px] font-medium text-muted-foreground">{t('settings.knowledge.sources')}</h5>
      {sources.length === 0 && (scope.emails ?? []).length === 0 && (scope.contacts ?? []).length === 0 && (
        <p className="text-muted-foreground">{t('settings.knowledge.empty')}</p>
      )}
      <ul className="flex flex-col gap-1">
        {sources.map((s) => (
          <Source key={`${s.kind}:${s.path}`} scope={scope} source={s} run={run} />
        ))}
      </ul>
      <ContactSources view={view} scope={scope} run={run} />
      <EmailSources
        view={view}
        scope={scope}
        run={run}
        onReconnect={onReconnect}
      >
        <Button
          variant="secondary"
          onClick={() => {
            void run(async () => {
              const picked = await chooseSources()
              if (picked.length > 0) {
                await addScopeSources(scope.id, picked)
              }
            })
          }}
        >
          <Plus aria-hidden className="size-4" />
          {t('settings.knowledge.add')}
        </Button>
        {KLEIA_KINDS.filter((k) => !sources.some((s) => s.kind === k.kind)).map((k) => (
          <AddKind key={k.kind} scope={scope} of={k} leaves={leaves} run={run} />
        ))}
        <AddContacts view={view} scope={scope} run={run} />
      </EmailSources>
    </article>
  )
}

/** The named scopes of the semantic search (ADR 0064). */
export function Scopes({ view, run, onReconnect }: { view: KnowledgeView; run: Run; onReconnect?: Reconnect }) {
  const { t } = useTranslation()
  const [name, setName] = useState('')
  const scopes = view.scopes ?? []
  const leaves = leavesFor(view)
  return (
    <section aria-labelledby="knowledge-scopes" className="flex flex-col gap-2">
      <h3 id="knowledge-scopes" className="font-semibold">
        {t('settings.knowledge.scopes.title')}
      </h3>
      <p className="text-[12px] text-muted-foreground">{t('settings.knowledge.scopes.hint')}</p>
      {scopes.map((s) => (
        <Scope key={s.id} view={view} scope={s} leaves={leaves} run={run} onReconnect={onReconnect} />
      ))}
      <form
        className="flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          void run(() => createScope(name)).then((ok) => {
            if (ok) {
              setName('')
            }
          })
        }}
      >
        <Input
          aria-label={t('settings.knowledge.scopes.nameLabel')}
          placeholder={t('settings.knowledge.scopes.namePlaceholder')}
          className="h-8 max-w-64"
          value={name}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />
        <Button type="submit" variant="secondary">
          <Plus aria-hidden className="size-4" />
          {t('settings.knowledge.scopes.create')}
        </Button>
      </form>
    </section>
  )
}
