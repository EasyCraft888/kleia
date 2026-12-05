import { BookOpen, RefreshCw } from 'lucide-react'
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
import { saveSetup } from '../model/saveSetup'
import {
  changed,
  currentChoices,
  offersOf,
  preselected,
  SETUP_CAPABILITIES,
  takesModel,
  TOOLKIT,
  type SetupCapability,
  type SetupChoice,
  type SetupOffer,
  type SetupSections,
} from '../model/setupChoices'
import { useDocuments } from '../model/useDocuments'
import { useKnowledge } from '../model/useKnowledge'
import { useLightModel } from '../model/useLightModel'
import { TOOLKIT_UPDATE_GUIDE, useToolkit, type ToolkitHealth } from '../model/useToolkit'
import { useTranscription } from '../model/useTranscription'

const CAPABILITY_KEYS = {
  transcription: 'settings.setup.capabilities.capability.transcription',
  document_analysis: 'settings.setup.capabilities.capability.document_analysis',
  embedding: 'settings.setup.capabilities.capability.embedding',
  light_model: 'settings.setup.capabilities.capability.light_model',
} as const

const HEALTH_KEYS: Record<
  ToolkitHealth,
  | 'settings.setup.capabilities.checking'
  | 'settings.setup.capabilities.answers'
  | 'settings.setup.capabilities.silent'
  | 'settings.setup.capabilities.unauthorized'
  | 'errors.settings.toolkit_outdated'
> = {
  checking: 'settings.setup.capabilities.checking',
  ready: 'settings.setup.capabilities.answers',
  unreachable: 'settings.setup.capabilities.silent',
  outdated: 'errors.settings.toolkit_outdated',
  unauthorized: 'settings.setup.capabilities.unauthorized',
}

/** The user guide page of the self-hosted toolkit (docs/user/toolkit.md). */
const TOOLKIT_PAGE = 'toolkit'

export interface SetupCapabilitiesProps {
  onBack: () => void
  /** Called once the choices are saved and the setup recorded as completed. */
  onDone: () => void
  /** Opens a page of the user guide, by its name. */
  onOpenGuide: (page: string) => void
}

/**
 * The toolkit step of the setup wizard: who transcribes, reads documents,
 * computes the embeddings and serves the light model of the micro-features. The Kleia toolkit is preselected when it
 * answers its health route; otherwise the step points to its user guide
 * page. Each capability may take a provider already configured, or be
 * skipped: it then stays not configured.
 */
export function SetupCapabilities(props: SetupCapabilitiesProps) {
  const toolkit = useToolkit()
  const transcription = useTranscription()
  const knowledge = useKnowledge()
  const documents = useDocuments()
  const lightModel = useLightModel()
  const failure =
    transcription.failure ?? knowledge.failure ?? documents.failure ?? lightModel.failure ?? toolkit.failure
  if (
    transcription.view === undefined ||
    knowledge.view === undefined ||
    documents.view === undefined ||
    lightModel.view === undefined
  ) {
    return failure === undefined ? null : (
      <p className="text-primary">
        <ErrorMessage error={failure} />
      </p>
    )
  }
  const sections = {
    transcription: transcription.view,
    knowledge: knowledge.view,
    documents: documents.view,
    lightModel: lightModel.view,
  }
  return (
    <Choices
      {...props}
      sections={sections}
      health={toolkit.health}
      onRetry={() => {
        void toolkit.run(() => Promise.resolve())
      }}
    />
  )
}

interface ChoicesProps extends SetupCapabilitiesProps {
  sections: SetupSections
  health: ToolkitHealth
  onRetry: () => void
}

function Choices({ sections, health, onRetry, onBack, onDone, onOpenGuide }: ChoicesProps) {
  const { t } = useTranslation()
  const current = currentChoices(sections)
  const offers = offersOf(sections)
  // A capability the user has not touched follows the preselection, which
  // moves to the toolkit once its health probe answers.
  const [touched, setTouched] = useState<Partial<Record<SetupCapability, SetupChoice>>>({})
  const [confirming, setConfirming] = useState(false)
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState<unknown>(undefined)
  const choices = Object.fromEntries(
    SETUP_CAPABILITIES.map((c) => [c, touched[c] ?? preselected(current[c], offers[c], health === 'ready')]),
  ) as Record<SetupCapability, SetupChoice>
  // Every change whose content leaves this computer shows its consent.
  const remote = SETUP_CAPABILITIES.filter(
    (c) => changed(current[c], choices[c]) && offers[c].some((o) => o.id === choices[c].provider && o.remote),
  )
  const save = () => {
    setBusy(true)
    setFailure(undefined)
    saveSetup(sections, current, choices)
      .then(onDone)
      .catch((error: unknown) => {
        setFailure(error)
      })
      .finally(() => {
        setBusy(false)
      })
  }
  return (
    <div className="flex flex-col gap-5">
      <p className="text-muted-foreground">{t('settings.setup.capabilities.description')}</p>
      <ToolkitStatus health={health} onRetry={onRetry} onOpenGuide={onOpenGuide} />
      {SETUP_CAPABILITIES.map((c) => (
        <CapabilityChoice
          key={c}
          capability={c}
          choice={choices[c]}
          offers={offers[c]}
          kept={current[c]}
          onChange={(next) => {
            setTouched({ ...touched, [c]: next })
          }}
        />
      ))}
      <p className="text-[12px] text-muted-foreground">{t('settings.setup.capabilities.vectorStore')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      <div className="flex gap-2">
        <Button variant="secondary" disabled={busy} onClick={onBack}>
          {t('settings.setup.back')}
        </Button>
        <Button
          variant="primary"
          disabled={busy}
          onClick={() => {
            if (remote.length > 0) {
              setConfirming(true)
            } else {
              save()
            }
          }}
        >
          {t('settings.setup.finish')}
        </Button>
      </div>
      <Consent
        open={confirming}
        onOpenChange={setConfirming}
        remote={remote}
        choices={choices}
        ffmpeg={sections.transcription.ffmpeg}
        onConfirm={() => {
          setConfirming(false)
          save()
        }}
      />
    </div>
  )
}

function ToolkitStatus({
  health,
  onRetry,
  onOpenGuide,
}: {
  health: ToolkitHealth
  onRetry: () => void
  onOpenGuide: (page: string) => void
}) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-start gap-2">
      <p role="status">{t(HEALTH_KEYS[health])}</p>
      {(health === 'unreachable' || health === 'outdated') && (
        <div className="flex flex-wrap gap-2">
          <Button
            onClick={() => {
              onOpenGuide(health === 'outdated' ? TOOLKIT_UPDATE_GUIDE : TOOLKIT_PAGE)
            }}
          >
            <BookOpen aria-hidden className="size-4" />
            {t('settings.setup.capabilities.guide')}
          </Button>
          <Button variant="secondary" onClick={onRetry}>
            <RefreshCw aria-hidden className="size-4" />
            {t('settings.setup.capabilities.retry')}
          </Button>
        </div>
      )}
    </div>
  )
}

/** The translated name of a provider: the Kleia toolkit's, or its id. */
function useProviderName() {
  const { t } = useTranslation()
  return (id: string) => (id === TOOLKIT ? t('settings.setup.capabilities.toolkit') : id)
}

interface CapabilityChoiceProps {
  capability: SetupCapability
  choice: SetupChoice
  offers: SetupOffer[]
  /** What the settings hold, offered even when no longer among the offers. */
  kept: SetupChoice
  onChange: (next: SetupChoice) => void
}

function CapabilityChoice({ capability, choice, offers, kept, onChange }: CapabilityChoiceProps) {
  const { t } = useTranslation()
  const name = useProviderName()
  const label = t(CAPABILITY_KEYS[capability])
  const ids = offers.map((o) => o.id)
  const extra = kept.provider !== '' && !ids.includes(kept.provider) ? [kept.provider] : []
  return (
    <div className="flex flex-col gap-1.5">
      <label className="flex items-center gap-2">
        <span className="w-40">{label}</span>
        <select
          className="h-8 rounded-md border bg-background px-2"
          value={choice.provider}
          onChange={(e) => {
            const provider = e.target.value
            onChange({ provider, model: provider === kept.provider ? kept.model : '' })
          }}
        >
          <option value="">{t('settings.setup.capabilities.skip')}</option>
          {[...ids, ...extra].map((id) => (
            <option key={id} value={id}>
              {name(id)}
            </option>
          ))}
        </select>
      </label>
      {takesModel(capability, choice.provider) && (
        <label className="ml-42 flex items-center gap-2">
          <span>{t('settings.setup.capabilities.model')}</span>
          <Input
            className="max-w-xs font-mono"
            aria-label={t('settings.setup.capabilities.modelOf', { capability: label })}
            value={choice.model}
            onChange={(e) => {
              onChange({ ...choice, model: e.target.value })
            }}
          />
        </label>
      )}
    </div>
  )
}

interface ConsentProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  remote: SetupCapability[]
  choices: Record<SetupCapability, SetupChoice>
  ffmpeg: boolean
  onConfirm: () => void
}

/** One dialog for every choice whose content leaves this computer, each with its section's consent. */
function Consent({ open, onOpenChange, remote, choices, ffmpeg, onConfirm }: ConsentProps) {
  const { t } = useTranslation()
  const name = useProviderName()
  const text = (c: SetupCapability) => {
    const provider = name(choices[c].provider)
    switch (c) {
      case 'transcription':
        return ffmpeg
          ? t('settings.transcription.consentSound', { provider })
          : t('settings.transcription.consentFile', { provider })
      case 'document_analysis':
        return t('settings.documents.consent.description')
      case 'embedding':
        return t('settings.knowledge.embedder.remote', { provider })
      case 'light_model':
        // Never remote: switching a micro-feature on is the consent (ADR 0098).
        return ''
    }
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="gap-4 p-5">
        <DialogHeader>
          <DialogTitle>{t('settings.setup.consent.title')}</DialogTitle>
          <DialogDescription>{t('settings.setup.consent.description')}</DialogDescription>
        </DialogHeader>
        <ul className="flex list-disc flex-col gap-1 pl-5">
          {remote.map((c) => (
            <li key={c}>{text(c)}</li>
          ))}
        </ul>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="secondary">{t('settings.setup.consent.cancel')}</Button>
          </DialogClose>
          <Button onClick={onConfirm}>{t('settings.setup.consent.confirm')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
