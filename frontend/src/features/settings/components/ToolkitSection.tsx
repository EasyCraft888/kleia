import { useState } from 'react'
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
import { setToolkit, type ToolkitView } from '../api/toolkit'
import { hostOf, leavesMachine } from '../model/leavesMachine'
import { useToolkit, type ToolkitHealth } from '../model/useToolkit'

type Run = (action: () => Promise<unknown>) => Promise<boolean>

const CAPABILITY_KEYS = {
  transcription: 'settings.toolkit.capability.transcription',
  document_analysis: 'settings.toolkit.capability.document_analysis',
  embedding: 'settings.toolkit.capability.embedding',
} as const

const HEALTH_KEYS: Record<
  ToolkitHealth,
  'settings.toolkit.checking' | 'settings.toolkit.answers' | 'settings.toolkit.silent'
> = {
  checking: 'settings.toolkit.checking',
  answers: 'settings.toolkit.answers',
  silent: 'settings.toolkit.silent',
}

const isCapability = (c: string): c is keyof typeof CAPABILITY_KEYS => c in CAPABILITY_KEYS

function Endpoint({ view, run }: { view: ToolkitView; run: Run }) {
  const { t } = useTranslation()
  const [url, setUrl] = useState(view.url)
  const [trusted, setTrusted] = useState(view.trusted)
  const [confirming, setConfirming] = useState(false)
  const capabilities = (view.capabilities ?? []).map((c) => (isCapability(c) ? t(CAPABILITY_KEYS[c]) : c)).join(', ')
  const address = url.trim() === '' ? view.defaultURL : url.trim()
  const changed = url.trim() !== view.url || trusted !== view.trusted
  // The consent covers every capability that uses the toolkit: asked only
  // when the new address leaves this computer and one of them would follow.
  const asks = leavesMachine(address, trusted) && capabilities !== ''
  const save = (consent: boolean) => {
    void run(() => setToolkit({ url: url.trim(), trusted, consent }))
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

/** Kleia toolkit: its address, whether it is trusted, whether it answers, and who uses it. */
export function ToolkitSection() {
  const { t } = useTranslation()
  const { view, health, failure, run } = useToolkit()
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.toolkit.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      <p role="status" className="text-[12px] text-muted-foreground">
        {t(HEALTH_KEYS[health])}
      </p>
      {view !== undefined && <Endpoint key={`${view.url}/${String(view.trusted)}`} view={view} run={run} />}
    </div>
  )
}
