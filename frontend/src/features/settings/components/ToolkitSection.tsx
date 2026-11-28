import { useState } from 'react'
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
import { setToolkit, type ToolkitView } from '../api/toolkit'
import { hostOf, leavesMachine } from '../model/leavesMachine'
import { TOOLKIT_UPDATE_GUIDE, useToolkit, type ToolkitHealth, type ToolkitRevision } from '../model/useToolkit'

type Run = (action: () => Promise<unknown>) => Promise<boolean>

const CAPABILITY_KEYS = {
  transcription: 'settings.toolkit.capability.transcription',
  document_analysis: 'settings.toolkit.capability.document_analysis',
  embedding: 'settings.toolkit.capability.embedding',
  // The toolkit's index is the same semantic search as its embeddings: one entry.
  vector_store: 'settings.toolkit.capability.embedding',
} as const

const HEALTH_KEYS: Record<
  ToolkitHealth,
  | 'settings.toolkit.checking'
  | 'settings.toolkit.answers'
  | 'settings.toolkit.silent'
  | 'settings.toolkit.unauthorized'
  | 'errors.settings.toolkit_outdated'
> = {
  checking: 'settings.toolkit.checking',
  ready: 'settings.toolkit.answers',
  unreachable: 'settings.toolkit.silent',
  // The same plain message as a capability that failed on it.
  outdated: 'errors.settings.toolkit_outdated',
  unauthorized: 'settings.toolkit.unauthorized',
}

/** The refusal shown under the address: a key that would travel over plain http off this computer. */
const INSECURE_TRANSPORT = 'settings.insecure_transport'

const isCapability = (c: string): c is keyof typeof CAPABILITY_KEYS => c in CAPABILITY_KEYS

function Endpoint({ view, run, addressError }: { view: ToolkitView; run: Run; addressError: unknown }) {
  const { t } = useTranslation()
  const [url, setUrl] = useState(view.url)
  const [trusted, setTrusted] = useState(view.trusted)
  const [apiKey, setApiKey] = useState('')
  const [confirming, setConfirming] = useState(false)
  const capabilities = [
    ...new Set((view.capabilities ?? []).map((c) => (isCapability(c) ? t(CAPABILITY_KEYS[c]) : c))),
  ].join(', ')
  const address = url.trim() === '' ? view.defaultURL : url.trim()
  const typedKey = apiKey.trim()
  const moved = url.trim() !== view.url || trusted !== view.trusted
  const changed = moved || typedKey !== ''
  // The consent covers every capability that uses the toolkit: asked only
  // when the new address leaves this computer and one of them would follow.
  // A new key alone keeps the consents.
  const asks = moved && leavesMachine(address, trusted) && capabilities !== ''
  const save = (consent: boolean) => {
    // The key is sent only when typed: it is written to the keychain, never read back.
    const choice =
      typedKey === '' ? { url: url.trim(), trusted, consent } : { url: url.trim(), trusted, consent, apiKey: typedKey }
    // A saved key leaves the field: replacing a key on the same address keeps
    // this form mounted, and the typed key must not stay in it.
    void run(() => setToolkit(choice)).then((saved) => {
      if (saved) {
        setApiKey('')
      }
    })
  }
  const clearKey = () => {
    void run(() => setToolkit({ url: view.url, trusted: view.trusted, consent: false, clearKey: true }))
  }
  return (
    <div className="flex flex-col gap-2">
      <label className="flex items-center gap-2">
        <span className="w-32">{t('settings.toolkit.address')}</span>
        <Input
          className="max-w-xs font-mono"
          placeholder={view.defaultURL}
          value={url}
          onChange={(e) => {
            setUrl(e.target.value)
          }}
        />
      </label>
      <p className="ml-34 text-[12px] text-muted-foreground">
        {t('settings.toolkit.addressHint', { url: view.defaultURL })}
      </p>
      {addressError !== undefined && (
        <p className="ml-34 text-[12px] text-primary">
          <ErrorMessage error={addressError} />
        </p>
      )}
      <label className="flex items-center gap-2">
        <span className="w-32">{t('settings.toolkit.apiKey')}</span>
        <Input
          className="max-w-xs font-mono"
          type="password"
          autoComplete="off"
          value={apiKey}
          onChange={(e) => {
            setApiKey(e.target.value)
          }}
        />
      </label>
      <div className="ml-34 flex flex-wrap items-center gap-2 text-[12px] text-muted-foreground">
        <span>{view.hasKey ? t('settings.toolkit.apiKeySaved') : t('settings.toolkit.apiKeyHint')}</span>
        {view.hasKey && (
          <Button variant="secondary" size="sm" onClick={clearKey}>
            {t('settings.toolkit.clearKey')}
          </Button>
        )}
      </div>
      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={trusted}
          onChange={(e) => {
            setTrusted(e.target.checked)
          }}
        />
        {t('settings.toolkit.trusted')}
      </label>
      <p className="ml-6 text-[12px] text-muted-foreground">{t('settings.toolkit.trustedHint')}</p>
      <p className="text-muted-foreground">
        {capabilities === '' ? t('settings.toolkit.unused') : t('settings.toolkit.usedBy', { capabilities })}
      </p>
      <div>
        <Button
          disabled={!changed}
          onClick={() => {
            if (asks) {
              setConfirming(true)
            } else {
              save(false)
            }
          }}
        >
          {t('settings.toolkit.save')}
        </Button>
      </div>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.toolkit.consentTitle', { host: hostOf(address) })}</DialogTitle>
            <DialogDescription>{t('settings.toolkit.consentDescription', { capabilities })}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">{t('settings.toolkit.cancel')}</Button>
            </DialogClose>
            <Button
              onClick={() => {
                setConfirming(false)
                save(true)
              }}
            >
              {t('settings.toolkit.consent')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

/** The detail line of an outdated toolkit, and the link to the update instructions. */
function Outdated({ revision, onOpenGuide }: { revision: ToolkitRevision; onOpenGuide?: (target: string) => void }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-start gap-1 text-[12px] text-muted-foreground">
      <p>
        {revision.serverVersion === ''
          ? t('settings.toolkit.outdatedRevision', { revision: revision.requiredRevision })
          : t('settings.toolkit.outdatedDetail', {
              version: revision.serverVersion,
              revision: revision.requiredRevision,
            })}
      </p>
      {onOpenGuide !== undefined && (
        <Button
          variant="link"
          size="sm"
          className="h-auto p-0"
          onClick={() => {
            onOpenGuide(TOOLKIT_UPDATE_GUIDE)
          }}
        >
          {t('settings.toolkit.updateGuide')}
        </Button>
      )}
    </div>
  )
}

/** Kleia toolkit: its address, whether it is trusted, its API key, its state, and who uses it. */
export function ToolkitSection({ onOpenGuide }: { onOpenGuide?: (target: string) => void } = {}) {
  const { t } = useTranslation()
  const { view, health, revision, failure, run } = useToolkit()
  const insecure = failure !== undefined && toAppError(failure).code === INSECURE_TRANSPORT
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.toolkit.description')}</p>
      {failure !== undefined && !insecure && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      <p role="status" className="text-[12px] text-muted-foreground">
        {t(HEALTH_KEYS[health])}
      </p>
      {health === 'outdated' && revision !== undefined && (
        <Outdated revision={revision} {...(onOpenGuide === undefined ? {} : { onOpenGuide })} />
      )}
      {view !== undefined && (
        <Endpoint
          key={`${view.url}/${String(view.trusted)}/${String(view.hasKey)}`}
          view={view}
          run={run}
          addressError={insecure ? failure : undefined}
        />
      )}
    </div>
  )
}
