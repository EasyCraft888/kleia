import { useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { completeSetup } from '../api/setup'
import { useSettings } from '../model/useSettings'
import { ProvidersSection, providersSectionProps } from './ProvidersSection'
import { SetupCapabilities } from './SetupCapabilities'

type Step = 'llm' | 'capabilities'

export interface SetupWizardProps {
  /** Called once the user went through the wizard, the setup recorded as completed. */
  onDone: () => void
  /** Opens a page of the user guide, by its name ("toolkit"). */
  onOpenGuide: (page: string) => void
}

/**
 * The setup wizard of the first launch (E38-15, ADR 0057): the
 * conversation model, then who transcribes, reads documents and computes
 * the embeddings. Each choice is saved by the service of its settings
 * section. The first step goes on once the provider of the default model
 * passed its connection test (F1-4). Setting it up later or finishing it
 * records the setup as completed: it no longer opens on its own, the
 * settings reopen it.
 */
export function SetupWizard({ onDone, onOpenGuide }: SetupWizardProps) {
  const { t } = useTranslation()
  const [step, setStep] = useState<Step>('llm')
  const [failure, setFailure] = useState<unknown>(undefined)
  const skip = () => {
    setFailure(undefined)
    completeSetup().then(onDone).catch(setFailure)
  }
  const number = step === 'llm' ? 1 : 2
  return (
    <section aria-labelledby="setup-step-title" className="h-full min-h-0 overflow-y-auto px-7 py-6">
      <div className="flex max-w-3xl flex-col gap-4">
        <p className="text-[12px] text-muted-foreground">{t('settings.setup.progress', { step: number, count: 2 })}</p>
        <h2 id="setup-step-title" className="text-[21px] font-semibold">
          {step === 'llm' ? t('settings.setup.llm.title') : t('settings.setup.capabilities.title')}
        </h2>
        {failure !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={failure} />
          </p>
        )}
        {step === 'llm' ? (
          <LlmStep
            onNext={() => {
              setStep('capabilities')
            }}
            onSkip={skip}
          />
        ) : (
          <SetupCapabilities
            onBack={() => {
              setStep('llm')
            }}
            onDone={onDone}
            onOpenGuide={onOpenGuide}
          />
        )}
      </div>
    </section>
  )
}

/**
 * The conversation model: the user's own provider and key, in the providers
 * section of the settings. Next waits for a passing test of the provider of
 * the default model; "Set up later" is the only way on without it.
 */
function LlmStep({ onNext, onSkip }: { onNext: () => void; onSkip: () => void }) {
  const { t } = useTranslation()
  const hintId = useId()
  const { settings, models, failure, run, check } = useSettings()
  const providerId = settings?.defaultModel.split('/')[0]
  const ready = settings?.providers?.find((provider) => provider.id === providerId)?.lastTest?.ok === true
  return (
    <div className="flex flex-col gap-5">
      <p className="text-muted-foreground">{t('settings.setup.llm.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {settings !== undefined && <ProvidersSection {...providersSectionProps(settings, models, run, check)} />}
      {/* Next stays disabled, so out of the focus order: its hint is a
          visible status, read in place and announced when it appears,
          besides describing Next. */}
      <p id={hintId} role="status" className="text-[12px] text-muted-foreground empty:hidden">
        {!ready && t('settings.setup.llm.testFirst')}
      </p>
      <div className="flex gap-2">
        <Button variant="secondary" onClick={onSkip}>
          {t('settings.setup.later')}
        </Button>
        <Button variant="primary" disabled={!ready} aria-describedby={ready ? undefined : hintId} onClick={onNext}>
          {t('settings.setup.next')}
        </Button>
      </div>
    </div>
  )
}
