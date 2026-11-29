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
import {
  setTranscriptionLanguage,
  setTranscriptionProvider,
  type TranscriptionChoiceView,
  type TranscriptionView,
} from '../api/transcription'
import { useTranscription } from '../model/useTranscription'

/** The languages offered besides automatic detection, as ISO 639-1 codes. */
const LANGUAGES = ['en', 'fr', 'de', 'es', 'it', 'pt', 'nl']

/** The provider name of the Kleia toolkit (ADR 0065): no model, its server chooses it (ADR 0084). */
const TOOLKIT = 'kleia_toolkit'

type Run = (action: () => Promise<unknown>) => Promise<boolean>

function Choice({ view, run }: { view: TranscriptionView; run: Run }) {
  const { t } = useTranslation()
  const providers = view.providers ?? []
  const [draft, setDraft] = useState<TranscriptionChoiceView>({ provider: view.provider, model: view.model })
  const [confirming, setConfirming] = useState(false)
  const local = draft.provider === ''
  const toolkit = draft.provider === TOOLKIT
  // A backend without the toolkit sends none: only the providers are offered.
  const toolkitOffer = view.toolkit ?? undefined
  const offers = toolkitOffer === undefined ? providers : [toolkitOffer, ...providers]
  const remote = offers.find((p) => p.id === draft.provider)?.remote === true
  const name = toolkit ? t('settings.transcription.toolkit') : draft.provider
  // A choice Kleia cannot build can be saved again as it is (a consent to
  // give again); one no longer offered stays shown, marked unavailable.
  const unavailable = view.unavailable !== ''
  const offered = view.provider === '' || offers.some((p) => p.id === view.provider)
  const changed = unavailable || draft.provider !== view.provider || (!local && !toolkit && draft.model !== view.model)
  const save = () => {
    void run(() => setTranscriptionProvider(local || toolkit ? { provider: draft.provider, model: '' } : draft))
  }
  return (
    <section aria-labelledby="transcription-choice" className="flex flex-col gap-2">
      <h3 id="transcription-choice" className="font-semibold">
        {t('settings.transcription.choice')}
      </h3>
      <label className="flex items-center gap-2">
        <span className="w-32">{t('settings.transcription.provider')}</span>
        <select
          className="h-8 rounded-md border bg-background px-2"
          value={draft.provider}
          onChange={(e) => {
            setDraft({ ...draft, provider: e.target.value })
          }}
        >
          <option value="">{t('settings.transcription.none')}</option>
          {toolkitOffer !== undefined && <option value={TOOLKIT}>{t('settings.transcription.toolkit')}</option>}
          {providers.map((p) => (
            <option key={p.id} value={p.id}>
              {p.id}
            </option>
          ))}
          {!offered && (
            <option value={view.provider}>
              {t('settings.transcription.unavailable', { provider: view.provider })}
            </option>
          )}
        </select>
      </label>
      {view.provider === '' && (
        <p role="status" className="rounded-md bg-brand-100 px-3 py-2 text-brand-800">
          {t('settings.transcription.notConfigured')}
        </p>
      )}
      {unavailable && (
        <p role="alert" className="rounded-md bg-brand-100 px-3 py-2 text-brand-800">
          {t('settings.transcription.unavailableNotice', { provider: view.provider })}
        </p>
      )}
      {!local && !toolkit && (
        <label className="flex items-center gap-2">
          <span className="w-32">{t('settings.transcription.model')}</span>
          <Input
            className="max-w-xs font-mono"
            value={draft.model}
            onChange={(e) => {
              setDraft({ ...draft, model: e.target.value })
            }}
          />
        </label>
      )}
      {toolkit && (
        <p className="ml-34 text-[12px] text-muted-foreground">{t('settings.transcription.modelToolkitHint')}</p>
      )}
      <div>
        <Button
          disabled={!changed || (!local && !toolkit && draft.model.trim() === '')}
          onClick={() => {
            if (remote) {
              setConfirming(true)
            } else {
              save()
            }
          }}
        >
          {t('settings.transcription.save')}
        </Button>
      </div>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.transcription.consentTitle', { provider: name })}</DialogTitle>
            <DialogDescription>
              {view.ffmpeg
                ? t('settings.transcription.consentSound', { provider: name })
                : t('settings.transcription.consentFile', { provider: name })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">{t('settings.transcription.cancel')}</Button>
            </DialogClose>
            <Button
              onClick={() => {
                setConfirming(false)
                save()
              }}
            >
              {t('settings.transcription.consent', { provider: name })}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}

function Language({ view, run }: { view: TranscriptionView; run: Run }) {
  const { t, i18n } = useTranslation()
  const options = view.language === '' || LANGUAGES.includes(view.language) ? LANGUAGES : [...LANGUAGES, view.language]
  const names = new Intl.DisplayNames([i18n.language], { type: 'language' })
  return (
    <label className="flex items-center gap-2">
      <span className="w-32">{t('settings.transcription.language')}</span>
      <select
        className="h-8 rounded-md border bg-background px-2"
        value={view.language}
        onChange={(e) => {
          const language = e.target.value
          void run(() => setTranscriptionLanguage(language))
        }}
      >
        <option value="">{t('settings.transcription.automatic')}</option>
        {options.map((code) => (
          <option key={code} value={code}>
            {names.of(code) ?? code}
          </option>
        ))}
      </select>
    </label>
  )
}

/** Transcription: who transcribes the attached recordings and the dictation. */
export function TranscriptionSection() {
  const { t } = useTranslation()
  const { view, failure, run } = useTranscription()
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.transcription.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {view !== undefined && (
        <>
          <Choice key={`${view.provider}/${view.model}`} view={view} run={run} />
          <p role="status" className="text-[12px] text-muted-foreground">
            {view.ffmpeg
              ? t('settings.transcription.ffmpegFound')
              : t('settings.transcription.ffmpegMissing', { limit: view.maxUploadMiB })}
          </p>
          <Language view={view} run={run} />
        </>
      )}
    </div>
  )
}
