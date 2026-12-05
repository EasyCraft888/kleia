import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Switch } from '@/shared/ui/switch'
import {
  setLightModelChoice,
  setLightModelSwitch,
  type LightModelChoiceView,
  type LightModelFeature,
  type LightModelSwitchView,
  type LightModelView,
} from '../api/lightModel'
import { useLightModel } from '../model/useLightModel'

/** The provider name of the Kleia toolkit (ADR 0065): no model, its gateway serves its own. */
const TOOLKIT = 'kleia_toolkit'

type Run = (action: () => Promise<unknown>) => Promise<boolean>

/** The switches, in the order of the settings, with their label and the hint that says what each sends. */
const SWITCHES = [
  {
    feature: 'suggestions',
    label: 'settings.lightModel.switches.suggestions',
    hint: 'settings.lightModel.switches.suggestionsHint',
  },
  {
    feature: 'titles',
    label: 'settings.lightModel.switches.titles',
    hint: 'settings.lightModel.switches.titlesHint',
  },
  {
    feature: 'command_summaries',
    label: 'settings.lightModel.switches.commandSummaries',
    hint: 'settings.lightModel.switches.commandSummariesHint',
  },
] as const

function switchOf(view: LightModelView, feature: LightModelFeature): LightModelSwitchView {
  switch (feature) {
    case 'suggestions':
      return view.switches.suggestions
    case 'titles':
      return view.switches.titles
    case 'command_summaries':
      return view.switches.commandSummaries
  }
}

/**
 * The choice: the saved one, or — none being saved — the light model in
 * force, the Kleia toolkit when it offers one. "None" is offered only when
 * nothing else would be in force; the toolkit, when it advertises a light
 * model or is the saved choice.
 */
function Choice({ view, run }: { view: LightModelView; run: Run }) {
  const { t } = useTranslation()
  const shown: LightModelChoiceView = { provider: view.effectiveProvider, model: view.effectiveModel }
  const [draft, setDraft] = useState<LightModelChoiceView>(shown)
  const toolkit = draft.provider === TOOLKIT
  const none = draft.provider === ''
  const offersToolkit = view.toolkitAdvertises || view.provider === TOOLKIT
  const providers = view.providers ?? []
  const changed = draft.provider !== shown.provider || (!none && !toolkit && draft.model.trim() !== shown.model)
  return (
    <section aria-labelledby="light-model-choice" className="flex flex-col gap-2">
      <h3 id="light-model-choice" className="font-semibold">
        {t('settings.lightModel.choice')}
      </h3>
      <label className="flex items-center gap-2">
        <span className="w-32">{t('settings.lightModel.provider')}</span>
        <select
          className="h-8 rounded-md border bg-background px-2"
          value={draft.provider}
          onChange={(e) => {
            setDraft({ provider: e.target.value, model: e.target.value === view.provider ? view.model : '' })
          }}
        >
          {!view.toolkitOffers && <option value="">{t('settings.lightModel.none')}</option>}
          {offersToolkit && <option value={TOOLKIT}>{t('settings.lightModel.toolkit')}</option>}
          {providers.map((id) => (
            <option key={id} value={id}>
              {id}
            </option>
          ))}
        </select>
      </label>
      {!none && !toolkit && (
        <label className="flex items-center gap-2">
          <span className="w-32">{t('settings.lightModel.model')}</span>
          <Input
            className="max-w-xs font-mono"
            value={draft.model}
            onChange={(e) => {
              setDraft({ ...draft, model: e.target.value })
            }}
          />
        </label>
      )}
      {toolkit && <p className="ml-34 text-[12px] text-muted-foreground">{t('settings.lightModel.toolkitHint')}</p>}
      <div>
        <Button
          disabled={!changed || (!none && !toolkit && draft.model.trim() === '')}
          onClick={() => {
            void run(() => setLightModelChoice(none || toolkit ? { provider: draft.provider, model: '' } : draft))
          }}
        >
          {t('settings.lightModel.save')}
        </Button>
      </div>
    </section>
  )
}

function Switches({ view, run }: { view: LightModelView; run: Run }) {
  const { t } = useTranslation()
  const available = view.effectiveProvider !== ''
  return (
    <section aria-labelledby="light-model-switches" className="flex flex-col gap-4">
      <h3 id="light-model-switches" className="font-semibold">
        {t('settings.lightModel.switches.title')}
      </h3>
      {!available && (
        <p role="status" className="rounded-md bg-brand-100 px-3 py-2 text-brand-800">
          {t('settings.lightModel.switches.chooseFirst')}
        </p>
      )}
      {SWITCHES.map(({ feature, label, hint }) => (
        <div key={feature} className="flex max-w-md items-start gap-3">
          <div className="flex-1">
            <Label htmlFor={`light-model-${feature}`}>{t(label)}</Label>
            <p id={`light-model-${feature}-hint`} className="text-[12px] text-muted-foreground">
              {t(hint)}
            </p>
          </div>
          <Switch
            id={`light-model-${feature}`}
            aria-describedby={`light-model-${feature}-hint`}
            disabled={!available}
            checked={switchOf(view, feature).on}
            onCheckedChange={(on) => {
              void run(() => setLightModelSwitch(feature, on))
            }}
          />
        </div>
      ))}
    </section>
  )
}

/** Light model: the model of the micro-features, and one switch per micro-feature (ADR 0098). */
export function LightModelSection() {
  const { t } = useTranslation()
  const { view, failure, run } = useLightModel()
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.lightModel.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {view !== undefined && (
        <>
          <Choice key={`${view.provider}/${view.model}/${view.effectiveProvider}`} view={view} run={run} />
          <Switches view={view} run={run} />
        </>
      )}
    </div>
  )
}
