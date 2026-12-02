import { useRef, useState } from 'react'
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
import { cn } from '@/shared/lib/cn'
import { setStore, testStore, type KnowledgeView } from '../api/knowledge'
import { hasEmailSources } from '../model/emailSource'
import { hostOf } from '../model/leavesMachine'
import { TOOLKIT } from '../model/setupChoices'

/** What the last connection test found. */
type Tested = { ok: true } | { failure: unknown }

/**
 * The vector store of the semantic search: this computer or the Kleia
 * toolkit's index (E45-5), which uses the toolkit's address, trust and
 * key. Changing it announces the full reindex, and, for a toolkit on
 * another computer not marked trusted, that the indexed content is sent
 * there: confirming is the consent.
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
  const [kind, setKindState] = useState(state.kind)
  const [confirming, setConfirming] = useState(false)
  const [tested, setTested] = useState<Tested | undefined>(undefined)
  const [testing, setTesting] = useState(false)
  // A test answers for the form it was run on: a reply to an older form is dropped.
  const generation = useRef(0)
  const setKind = (next: string) => {
    generation.current++
    setKindState(next)
    setTested(undefined)
    setTesting(false)
  }
  const toolkit = kind === TOOLKIT
  // The toolkit's address, as the backend reports it: the chosen store's,
  // else the toolkit's offer.
  const toolkitAddress = state.kind === TOOLKIT ? state.url : (view.toolkit?.url ?? '')
  const test = async () => {
    const mine = ++generation.current
    setTesting(true)
    let result: Tested
    try {
      await testStore({ kind })
      result = { ok: true }
    } catch (failure: unknown) {
      result = { failure }
    }
    if (generation.current === mine) {
      setTesting(false)
      setTested(result)
    }
  }
  const leaves = toolkit && view.toolkit?.remote === true
  const host = hostOf(toolkitAddress)
  // The toolkit's Qdrant refusing the gateway's own key is the server's to
  // fix: no key to type here, whether a pass or a test met it.
  const unauthorized = 'knowledge.store_unauthorized'
  const storeError = state.error === unauthorized ? t('settings.knowledge.store.toolkitUnauthorized') : undefined
  const testError =
    tested !== undefined && 'failure' in tested ? (
      toAppError(tested.failure).code === unauthorized ? (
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
          checked={!toolkit}
          onChange={() => {
            setKind('')
          }}
        />
        {t('settings.knowledge.store.local')}
      </label>
      <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.knowledge.store.localHint')}</p>
      <label className="flex items-center gap-2">
        <input
          type="radio"
          name="store"
          checked={toolkit}
          onChange={() => {
            setKind(TOOLKIT)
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
      {toolkit && (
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
        {toolkit && (
          <Button
            variant="secondary"
            disabled={testing}
            onClick={() => {
              void test()
            }}
          >
            {t('settings.knowledge.store.test')}
          </Button>
        )}
        <Button
          disabled={kind === state.kind}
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
                void run(() => setStore({ kind }))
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
