import { File, Folder, FolderX, Plus, Trash2, TriangleAlert } from 'lucide-react'
import { useRef, useState } from 'react'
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
  addSources,
  chooseSources,
  IndexerState,
  removeSource,
  setEmbedder,
  testEmbedder,
  type KnowledgeEmbedderView,
  type KnowledgeView,
  type ModelDownload,
} from '../api/knowledge'
import { useKnowledge } from '../model/useKnowledge'
import { VectorStore } from './VectorStore'

const megabytes = (bytes: number) => Math.round(bytes / 1_000_000)

function Sources({ view, run }: { view: KnowledgeView; run: (a: () => Promise<unknown>) => Promise<boolean> }) {
  const { t } = useTranslation()
  const sources = view.sources ?? []
  return (
    <section aria-labelledby="knowledge-sources" className="flex flex-col gap-2">
      <h3 id="knowledge-sources" className="font-semibold">
        {t('settings.knowledge.sources')}
      </h3>
      {sources.length === 0 && <p className="text-muted-foreground">{t('settings.knowledge.empty')}</p>}
      <ul className="flex flex-col gap-1">
        {sources.map((s) => {
          const Icon = s.kind === 'folder' ? Folder : s.kind === 'file' ? File : FolderX
          return (
            <li key={s.path} className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5">
              <Icon aria-hidden className="size-4 text-muted-foreground" />
              <code className="flex-1 truncate font-mono text-[12px]">{s.path}</code>
              <span className="text-[12px] text-muted-foreground">
                {s.kind === 'missing'
                  ? t('settings.knowledge.missing')
                  : t('settings.knowledge.indexed', {
                      files: t('settings.knowledge.files', { count: s.files }),
                      passages: t('settings.knowledge.passages', { count: s.chunks }),
                    })}
              </span>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t('settings.knowledge.remove', { path: s.path })}
                onClick={() => {
                  void run(() => removeSource(s.path))
                }}
              >
                <Trash2 aria-hidden className="size-3.5" />
              </Button>
            </li>
          )
        })}
      </ul>
      <div>
        <Button
          onClick={() => {
            void run(async () => {
              const picked = await chooseSources()
              if (picked.length > 0) {
                await addSources(picked)
              }
            })
          }}
        >
          <Plus aria-hidden className="size-4" />
          {t('settings.knowledge.add')}
        </Button>
      </div>
    </section>
  )
}

function Status({ view, download }: { view: KnowledgeView; download: ModelDownload | undefined }) {
  const { t } = useTranslation()
  const p = view.progress
  const local = view.embedder.provider === ''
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
      {local && (
        <p className="text-[12px] text-muted-foreground">
          {download !== undefined
            ? t('settings.knowledge.model.downloading', {
                percent: Math.floor((100 * download.done) / Math.max(download.total, 1)),
                total: megabytes(download.total),
              })
            : view.model.present
              ? t('settings.knowledge.model.present', { size: megabytes(view.model.size) })
              : t('settings.knowledge.model.absent', { size: megabytes(view.model.size) })}
        </p>
      )}
      {local && !view.model.runtime && (
        <p role="alert" className="text-primary">
          {t('settings.knowledge.model.noRuntime')}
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
  const providers = view.providers ?? []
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
  const local = draft.provider === ''
  const remote = providers.find((p) => p.id === draft.provider)?.remote === true
  const changed =
    draft.provider !== view.embedder.provider ||
    (!local && (draft.model !== view.embedder.model || draft.dimensions !== view.embedder.dimensions))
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
            checked={local}
            onChange={() => {
              setDraft({ provider: '', model: '', dimensions: 0 })
            }}
          />
          {t('settings.knowledge.embedder.local')}
        </label>
        <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.embedder.localHint')}</p>
        <label className="flex items-center gap-2">
          <input
            type="radio"
            name="embedder"
            checked={!local}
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
      {!local && (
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
                  {p.id}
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
              {t('settings.knowledge.embedder.remote', { provider: draft.provider })}
            </p>
          )}
        </div>
      )}
      {!local && (
        <div className="ml-6">
          <TestResult tested={tested} />
        </div>
      )}
      <div className="flex gap-2">
        {!local && (
          <Button
            variant="secondary"
            disabled={testing || draft.model.trim() === ''}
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
          {remote && <p className="text-brand-800">{t('settings.knowledge.embedder.remote', { provider: draft.provider })}</p>}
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

/** Semantic search: the indexed sources, the progress, the embedder and the vector store. */
export function KnowledgeSection() {
  const { t } = useTranslation()
  const { view, download, failure, run } = useKnowledge()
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
          <Sources view={view} run={run} />
          <Status view={view} download={download} />
          <Embedder key={`${view.embedder.provider}/${view.embedder.model}`} view={view} run={run} />
          <VectorStore
            key={`${view.store.kind}/${view.store.url}/${view.store.collection}/${String(view.store.trusted)}`}
            view={view}
            run={run}
          />
        </>
      )}
    </div>
  )
}
