import { TriangleAlert } from 'lucide-react'
import { useRef, useState } from 'react'
import { ErrorMessage, useErrorMessage } from '@/shared/errors'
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
  IndexerState,
  setEmbedder,
  testEmbedder,
  type KnowledgeEmbedderView,
  type KnowledgeView,
} from '../api/knowledge'
import { hasEmailSources } from '../model/emailSource'
import { useKnowledge } from '../model/useKnowledge'
import { Scopes } from './Scopes'
import { VectorStore } from './VectorStore'

/** The provider name of the Kleia toolkit (ADR 0065): no model needed, the toolkit's by default. */
const TOOLKIT = 'kleia_toolkit'

function Status({ view }: { view: KnowledgeView }) {
  const { t } = useTranslation()
  const p = view.progress
  return (
    <section aria-labelledby="knowledge-status" className="flex flex-col gap-1">
      <h3 id="knowledge-status" className="font-semibold">
        {t('settings.knowledge.status')}
      </h3>
      <p role="status">
        {p.state === IndexerState.Indexing
          ? t('settings.knowledge.progress.indexing', { done: p.done, files: p.files })
          : p.state === IndexerState.Failed
            ? t('settings.knowledge.progress.failed')
            : t('settings.knowledge.progress.idle', { done: p.done, files: p.files })}
      </p>
      {p.state === IndexerState.Indexing && p.current !== undefined && p.current !== '' && (
        <p className="truncate text-[12px] text-muted-foreground">
          {t('settings.knowledge.progress.current', { path: p.current })}
        </p>
      )}
      {p.state === IndexerState.Failed && p.error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={{ code: p.error }} />
        </p>
      )}
      <NotIndexed progress={p} />
    </section>
  )
}

/** The file name of a path, whatever its separator. */
function baseName(path: string): string {
  return path.split(/[/\\]/).pop() ?? path
}

/**
 * The files the indexer could not index (E25-2): each by its name, with
 * the reason its code gives; the list is bounded, the count is not.
 */
function NotIndexed({ progress }: { progress: KnowledgeView['progress'] }) {
  const { t } = useTranslation()
  const message = useErrorMessage()
  const failed = progress.failed ?? []
  const count = progress.failedCount ?? failed.length
  if (count === 0) {
    return null
  }
  return (
    <section aria-labelledby="knowledge-not-indexed" className="mt-2 flex flex-col gap-1">
      <h4 id="knowledge-not-indexed" className="font-medium">
        {t('settings.knowledge.notIndexed.title', { count })}
      </h4>
      <ul className="flex flex-col gap-1 text-[12px]">
        {failed.map((f) => (
          <li key={f.ref}>
            <span className="font-medium" title={f.ref}>
              {baseName(f.ref)}
            </span>{' '}
            <span className="text-muted-foreground">{message({ code: f.code, params: f.params ?? {} })}</span>
          </li>
        ))}
      </ul>
      {count > failed.length && (
        <p className="text-[12px] text-muted-foreground">
          {t('settings.knowledge.notIndexed.more', { count: count - failed.length })}
        </p>
      )}
    </section>
  )
}

/** What the last test of the form found: the size of the vectors, or the refusal. */
type Tested = { dimensions: number } | { failure: unknown }

/** The live region stays rendered, empty, so that a screen reader announces the result. */
function TestResult({ tested }: { tested: Tested | undefined }) {
  const { t } = useTranslation()
  return (
    <p
      aria-live="polite"
      className={tested !== undefined && 'failure' in tested ? 'text-primary' : 'text-muted-foreground'}
    >
      {tested === undefined ? null : 'failure' in tested ? (
        <ErrorMessage error={tested.failure} />
      ) : (
        t('settings.knowledge.embedder.tested', { dimensions: tested.dimensions })
      )}
    </p>
  )
}

function Embedder({ view, run }: { view: KnowledgeView; run: (a: () => Promise<unknown>) => Promise<boolean> }) {
  const { t } = useTranslation()
  // The toolkit first, when the backend offers it, then the providers.
  const toolkitOffer = view.toolkit ?? undefined
  const providers = toolkitOffer === undefined ? (view.providers ?? []) : [toolkitOffer, ...(view.providers ?? [])]
  const [draft, setDraftState] = useState<KnowledgeEmbedderView>(view.embedder)
  const [confirming, setConfirming] = useState(false)
  const [tested, setTested] = useState<Tested | undefined>(undefined)
  const [testing, setTesting] = useState(false)
  // A test answers for the form it was run on: every edit and every new
  // test starts a new generation, and a reply of an older one is dropped.
  const generation = useRef(0)
  const setDraft = (next: KnowledgeEmbedderView) => {
    generation.current++
    setDraftState(next)
    setTested(undefined)
    setTesting(false)
  }
  const test = async () => {
    const asked = draft
    const mine = ++generation.current
    setTesting(true)
    let result: Tested
    try {
      const { dimensions } = await testEmbedder(asked)
      result = { dimensions }
    } catch (failure: unknown) {
      result = { failure }
    }
    if (generation.current !== mine) {
      return
    }
    setTesting(false)
    setTested(result)
    if ('dimensions' in result && asked.dimensions === 0) {
      setDraftState({ ...asked, dimensions: result.dimensions })
    }
  }
  // No provider is no embedder: the semantic search is off (E38-17).
  const none = draft.provider === ''
  const remote = providers.find((p) => p.id === draft.provider)?.remote === true
  const toolkit = draft.provider === TOOLKIT
  const name = (id: string) => (id === TOOLKIT ? t('settings.knowledge.embedder.toolkit') : id)
  const changed =
    draft.provider !== view.embedder.provider ||
    (!none && (draft.model !== view.embedder.model || draft.dimensions !== view.embedder.dimensions))
  return (
    <section aria-labelledby="knowledge-embedder" className="flex flex-col gap-2">
      <h3 id="knowledge-embedder" className="font-semibold">
        {t('settings.knowledge.embedder.title')}
      </h3>
      <fieldset className="flex flex-col gap-2">
        <legend className="sr-only">{t('settings.knowledge.embedder.title')}</legend>
        <label className="flex items-center gap-2">
          <input
            type="radio"
            name="embedder"
            checked={none}
            onChange={() => {
              setDraft({ provider: '', model: '', dimensions: 0 })
            }}
          />
          {t('settings.knowledge.embedder.none')}
        </label>
        <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.embedder.noneHint')}</p>
        <label className="flex items-center gap-2">
          <input
            type="radio"
            name="embedder"
            checked={!none}
            disabled={providers.length === 0}
            onChange={() => {
              setDraft({ ...draft, provider: providers[0]?.id ?? '' })
            }}
          />
          {t('settings.knowledge.embedder.provider')}
        </label>
        {providers.length === 0 && (
          <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.embedder.noProvider')}</p>
        )}
      </fieldset>
      {!none && (
        <div className="ml-6 flex flex-col gap-2">
          <label className="flex items-center gap-2">
            <span className="w-32">{t('settings.knowledge.embedder.providerLabel')}</span>
            <select
              className="h-8 rounded-md border bg-background px-2"
              value={draft.provider}
              onChange={(e) => {
                setDraft({ ...draft, provider: e.target.value })
              }}
            >
              {providers.map((p) => (
                <option key={p.id} value={p.id}>
                  {name(p.id)}
                </option>
              ))}
            </select>
          </label>
          <label className="flex items-center gap-2">
            <span className="w-32">{t('settings.knowledge.embedder.model')}</span>
            <Input
              className="max-w-xs font-mono"
              value={draft.model}
              onChange={(e) => {
                setDraft({ ...draft, model: e.target.value })
              }}
            />
          </label>
          {toolkit && (
            <p className="ml-34 text-[12px] text-muted-foreground">
              {t('settings.knowledge.embedder.modelToolkitHint')}
            </p>
          )}
          <label className="flex items-center gap-2">
            <span className="w-32">{t('settings.knowledge.embedder.dimensions')}</span>
            <Input
              className="w-28"
              type="number"
              min={1}
              value={draft.dimensions === 0 ? '' : String(draft.dimensions)}
              onChange={(e) => {
                setDraft({ ...draft, dimensions: Number(e.target.value) || 0 })
              }}
            />
          </label>
          {remote && (
            <p role="alert" className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-brand-800">
              <TriangleAlert aria-hidden className="mt-0.5 size-4 flex-none" />
              {t('settings.knowledge.embedder.remote', { provider: name(draft.provider) })}
            </p>
          )}
        </div>
      )}
      {!none && (
        <div className="ml-6">
          <TestResult tested={tested} />
        </div>
      )}
      <div className="flex gap-2">
        {!none && (
          <Button
            variant="secondary"
            disabled={testing || (!toolkit && draft.model.trim() === '')}
            onClick={() => {
              void test()
            }}
          >
            {t('settings.knowledge.embedder.test')}
          </Button>
        )}
        <Button
          disabled={!changed}
          onClick={() => {
            setConfirming(true)
          }}
        >
          {t('settings.knowledge.embedder.save')}
        </Button>
      </div>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.knowledge.embedder.confirmTitle')}</DialogTitle>
            <DialogDescription>{t('settings.knowledge.embedder.confirmDescription')}</DialogDescription>
          </DialogHeader>
          {remote && (
            <p className="text-brand-800">
              {t('settings.knowledge.embedder.remote', { provider: name(draft.provider) })}
            </p>
          )}
          {hasEmailSources(view) && (
            <p className={remote ? 'text-brand-800' : undefined}>
              {remote
                ? t('settings.knowledge.emails.leaves', { host: name(draft.provider) })
                : t('settings.knowledge.emails.reindexed')}
            </p>
          )}
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">{t('settings.knowledge.embedder.cancel')}</Button>
            </DialogClose>
            <Button
              onClick={() => {
                setConfirming(false)
                void run(() => setEmbedder(draft))
              }}
            >
              {t('settings.knowledge.embedder.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}

export interface KnowledgeSectionProps {
  /** Opens an email account in Settings › Emails, to sign in again. */
  onReconnect?: (account: string) => void
  /** Opens Settings › Kleia toolkit, where the toolkit's address is changed. */
  onOpenToolkit?: () => void
}

/** Semantic search: the indexed sources, the progress, the embedder and the vector store. */
export function KnowledgeSection({ onReconnect, onOpenToolkit }: KnowledgeSectionProps = {}) {
  const { t } = useTranslation()
  const { view, failure, run } = useKnowledge()
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.knowledge.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {view !== undefined && (
        <>
          <Scopes view={view} run={run} {...(onReconnect === undefined ? {} : { onReconnect })} />
          <Status view={view} />
          <Embedder key={`${view.embedder.provider}/${view.embedder.model}`} view={view} run={run} />
          <VectorStore
            key={`${view.store.kind}/${view.store.url}/${view.store.collection}/${String(view.store.trusted)}`}
            view={view}
            run={run}
            {...(onOpenToolkit === undefined ? {} : { onOpenToolkit })}
          />
        </>
      )}
    </div>
  )
}
