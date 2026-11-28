import { useRef, useState, type ReactNode } from 'react'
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
import { setStore, setStoreKey, testStore, type KnowledgeStoreView, type KnowledgeView } from '../api/knowledge'
import { hasEmailSources } from '../model/emailSource'
import { hostOf, leavesMachine } from '../model/leavesMachine'

const QDRANT = 'qdrant'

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
 * The vector store of the semantic search: this computer or a Qdrant
 * server. Changing it announces the full reindex, and, for a server on
 * another computer not marked trusted, that the indexed content is sent
 * there: confirming is the consent.
 */
export function VectorStore({
  view,
  run,
}: {
  view: KnowledgeView
  run: (a: () => Promise<unknown>) => Promise<boolean>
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
  const store: KnowledgeStoreView = qdrant
    ? { kind: QDRANT, url: draft.url.trim(), collection: draft.collection.trim(), trusted: draft.trusted }
    : { kind: '', url: '', collection: '', trusted: false }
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
  const leaves = qdrant && leavesMachine(store.url, store.trusted)
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-2 font-semibold">{t('settings.knowledge.store.title')}</legend>
      <label className="flex items-center gap-2">
        <input
          type="radio"
          name="store"
          checked={!qdrant}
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
          <p
            aria-live="polite"
            className={tested !== undefined && 'failure' in tested ? 'text-primary' : 'text-muted-foreground'}
          >
            {tested === undefined ? null : 'failure' in tested ? (
              <ErrorMessage error={tested.failure} />
            ) : (
              t('settings.knowledge.store.tested')
            )}
          </p>
        </div>
      )}
      {state.kind !== '' && state.error !== '' && (
        <p className="text-primary">
          <ErrorMessage error={{ code: state.error }} />
        </p>
      )}
      <div className="flex gap-2">
        {qdrant && (
          <Button
            variant="secondary"
            disabled={testing || store.url === ''}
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
          {leaves && (
            <p className="text-brand-800">{t('settings.knowledge.store.leaves', { host: hostOf(store.url) })}</p>
          )}
          {hasEmailSources(view) && (
            <p className={leaves ? 'text-brand-800' : undefined}>
              {leaves
                ? t('settings.knowledge.emails.leaves', { host: hostOf(store.url) })
                : t('settings.knowledge.emails.reindexed')}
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
