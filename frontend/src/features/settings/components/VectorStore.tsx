import { useRef, useState, type ReactNode } from 'react'
import { ErrorMessage, toAppError } from '@/shared/errors'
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
import { cn } from '@/shared/lib/cn'
import { setStore, setStoreKey, testStore, type KnowledgeStoreView, type KnowledgeView } from '../api/knowledge'
import { hasEmailSources } from '../model/emailSource'
import { hostOf, leavesMachine } from '../model/leavesMachine'

const QDRANT = 'qdrant'
/** The Kleia toolkit's index (E45-5): the toolkit's address, trust and key, none of its own. */
const TOOLKIT = 'kleia_toolkit'

/** The form of the store: what SetStore receives, and the key typed, if any. */
interface Draft {
  kind: string
  url: string
  collection: string
  trusted: boolean
  apiKey: string
}

/** What the last connection test found. */
type Tested = { ok: true } | { failure: unknown }

/** A labelled field of the Qdrant form. */
function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1">
      <label className="flex items-center gap-2">
        <span className="w-32">{label}</span>
        {children}
      </label>
      {hint !== undefined && <p className="ml-34 text-[12px] text-muted-foreground">{hint}</p>}
    </div>
  )
}

/**
 * The vector store of the semantic search: this computer, a Qdrant server
 * or the Kleia toolkit's index. Changing it announces the full reindex,
 * and, for a server or a toolkit on another computer not marked trusted,
 * that the indexed content is sent there: confirming is the consent.
 */
export function VectorStore({
  view,
  run,
  onOpenToolkit,
}: {
  view: KnowledgeView
  run: (a: () => Promise<unknown>) => Promise<boolean>
  /** Opens Settings › Kleia toolkit, where the toolkit's address is changed. */
  onOpenToolkit?: () => void
}) {
  const { t } = useTranslation()
  const state = view.store
  const [draft, setDraftState] = useState<Draft>({
    kind: state.kind,
    url: state.url,
    collection: state.collection,
    trusted: state.trusted,
    apiKey: '',
  })
  const [confirming, setConfirming] = useState(false)
  const [tested, setTested] = useState<Tested | undefined>(undefined)
  const [testing, setTesting] = useState(false)
  // A test answers for the form it was run on: a reply to an older form is dropped.
  const generation = useRef(0)
  const setDraft = (next: Draft) => {
    generation.current++
    setDraftState(next)
    setTested(undefined)
    setTesting(false)
  }
  const qdrant = draft.kind === QDRANT
  const toolkit = draft.kind === TOOLKIT
  const store: KnowledgeStoreView = qdrant
    ? { kind: QDRANT, url: draft.url.trim(), collection: draft.collection.trim(), trusted: draft.trusted }
    : { kind: toolkit ? TOOLKIT : '', url: '', collection: '', trusted: false }
  // The toolkit's address, as the backend reports it: the chosen store's,
  // else the toolkit's offer.
  const toolkitAddress = state.kind === TOOLKIT ? state.url : (view.toolkit?.url ?? '')
  const test = async () => {
    const mine = ++generation.current
    setTesting(true)
    let result: Tested
    try {
      await testStore(draft.apiKey.trim() === '' ? store : { ...store, apiKey: draft.apiKey.trim() })
      result = { ok: true }
    } catch (failure: unknown) {
      result = { failure }
    }
    if (generation.current === mine) {
      setTesting(false)
      setTested(result)
    }
  }
  // The store first: the key is then saved for its address, and a store
  // refused leaves the keychain alone.
  const save = async () => {
    const key = draft.apiKey.trim()
    await setStore(store)
    if (qdrant && key !== '') {
      await setStoreKey(key)
    }
  }
  const changed =
    draft.kind !== state.kind ||
    (qdrant &&
      (store.url !== state.url ||
        store.collection !== state.collection ||
        draft.trusted !== state.trusted ||
        draft.apiKey.trim() !== ''))
  const leaves = qdrant ? leavesMachine(store.url, store.trusted) : toolkit && view.toolkit?.remote === true
  const host = hostOf(qdrant ? store.url : toolkitAddress)
  // The toolkit's Qdrant refusing the gateway's own key is the server's to
  // fix: no key to type here, whether a pass or a test met it.
  const unauthorized = 'knowledge.store_unauthorized'
  const storeError =
    state.kind === TOOLKIT && state.error === unauthorized
      ? t('settings.knowledge.store.toolkitUnauthorized')
      : undefined
  const testError =
    tested !== undefined && 'failure' in tested ? (
      toolkit && toAppError(tested.failure).code === unauthorized ? (
        t('settings.knowledge.store.toolkitUnauthorized')
      ) : (
        <ErrorMessage error={tested.failure} />
      )
    ) : undefined
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-2 font-semibold">{t('settings.knowledge.store.title')}</legend>
      <label className="flex items-center gap-2">
        <input
          type="radio"
          name="store"
          checked={!qdrant && !toolkit}
          onChange={() => {
            setDraft({ ...draft, kind: '' })
          }}
        />
        {t('settings.knowledge.store.local')}
      </label>
      <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.store.localHint')}</p>
      <label className="flex items-center gap-2">
        <input
          type="radio"
          name="store"
          checked={qdrant}
          onChange={() => {
            setDraft({ ...draft, kind: QDRANT })
          }}
        />
        {t('settings.knowledge.store.qdrant')}
      </label>
      <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.store.qdrantHint')}</p>
      <label className="flex items-center gap-2">
        <input
          type="radio"
          name="store"
          checked={toolkit}
          onChange={() => {
            setDraft({ ...draft, kind: TOOLKIT })
          }}
        />
        {t('settings.knowledge.store.toolkit')}
      </label>
      <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.store.toolkitHint')}</p>
      {toolkit && (
        <p className="ml-6">
          {t('settings.knowledge.store.toolkitUses', { address: toolkitAddress })}{' '}
          {onOpenToolkit !== undefined && (
            <Button variant="link" onClick={onOpenToolkit}>
              {t('settings.knowledge.store.toolkitChange')}
            </Button>
          )}
        </p>
      )}
      {qdrant && (
        <div className="ml-6 flex flex-col gap-2">
          <Field label={t('settings.knowledge.store.address')} hint={t('settings.knowledge.store.addressHint')}>
            <Input
              className="max-w-xs font-mono"
              value={draft.url}
              onChange={(e) => {
                setDraft({ ...draft, url: e.target.value })
              }}
            />
          </Field>
          <Field label={t('settings.knowledge.store.apiKey')} hint={t('settings.knowledge.store.apiKeyHint')}>
            <Input
              className="max-w-xs font-mono"
              type="password"
              autoComplete="off"
              value={draft.apiKey}
              onChange={(e) => {
                setDraft({ ...draft, apiKey: e.target.value })
              }}
            />
          </Field>
          <Field label={t('settings.knowledge.store.collection')} hint={t('settings.knowledge.store.collectionHint')}>
            <Input
              className="max-w-xs font-mono"
              value={draft.collection}
              onChange={(e) => {
                setDraft({ ...draft, collection: e.target.value })
              }}
            />
          </Field>
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={draft.trusted}
              onChange={(e) => {
                setDraft({ ...draft, trusted: e.target.checked })
              }}
            />
            {t('settings.knowledge.store.trusted')}
          </label>
          <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.store.trustedHint')}</p>
        </div>
      )}
      {(qdrant || toolkit) && (
        <p
          aria-live="polite"
          className={cn('ml-6', tested !== undefined && 'failure' in tested ? 'text-primary' : 'text-muted-foreground')}
        >
          {tested === undefined ? null : (testError ?? t('settings.knowledge.store.tested'))}
        </p>
      )}
      {state.kind !== '' && state.error !== '' && (
        <p className="text-primary">{storeError ?? <ErrorMessage error={{ code: state.error }} />}</p>
      )}
      <div className="flex gap-2">
        {(qdrant || toolkit) && (
          <Button
            variant="secondary"
            disabled={testing || (qdrant && store.url === '')}
            onClick={() => {
              void test()
            }}
          >
            {t('settings.knowledge.store.test')}
          </Button>
        )}
        <Button
          disabled={!changed || (qdrant && store.url === '')}
          onClick={() => {
            setConfirming(true)
          }}
        >
          {t('settings.knowledge.store.save')}
        </Button>
      </div>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.knowledge.store.confirmTitle')}</DialogTitle>
            <DialogDescription>{t('settings.knowledge.store.confirmDescription')}</DialogDescription>
          </DialogHeader>
          {leaves && <p className="text-brand-800">{t('settings.knowledge.store.leaves', { host })}</p>}
          {hasEmailSources(view) && (
            <p className={leaves ? 'text-brand-800' : undefined}>
              {leaves ? t('settings.knowledge.emails.leaves', { host }) : t('settings.knowledge.emails.reindexed')}
            </p>
          )}
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">{t('settings.knowledge.store.cancel')}</Button>
            </DialogClose>
            <Button
              onClick={() => {
                setConfirming(false)
                void run(save)
              }}
            >
              {t('settings.knowledge.store.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </fieldset>
  )
}
