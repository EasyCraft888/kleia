import { consentToToolkit, setDocumentProvider } from '../api/documents'
import { setEmbedder, testEmbedder } from '../api/knowledge'
import { setLightModelChoice } from '../api/lightModel'
import { completeSetup } from '../api/setup'
import { setTranscriptionProvider } from '../api/transcription'
import {
  changed,
  lightModelFollowsToolkit,
  offersOf,
  TOOLKIT,
  type SetupCapability,
  type SetupChoice,
  type SetupSections,
} from './setupChoices'

/**
 * Saves the choices of the wizard that change the settings, each through
 * the service of its settings section — same validation, same consent
 * records, same log lines (E38-15) — then records that the user went
 * through the wizard. The user has already accepted, in the wizard, the
 * consent of every remote choice. The first refusal stops the save and is
 * thrown with its code: nothing is recorded as completed.
 */
export async function saveSetup(
  sections: SetupSections,
  current: Record<SetupCapability, SetupChoice>,
  choices: Record<SetupCapability, SetupChoice>,
): Promise<void> {
  const t = choices.transcription
  if (changed(current.transcription, t)) {
    await setTranscriptionProvider(
      t.provider === '' ? { provider: '', model: '' } : { provider: t.provider, model: t.model.trim() },
    )
  }
  const d = choices.document_analysis
  if (changed(current.document_analysis, d)) {
    if (offersOf(sections).document_analysis.some((o) => o.id === d.provider && o.remote)) {
      await consentToToolkit()
    }
    await setDocumentProvider(d.provider)
  }
  const e = choices.embedding
  if (changed(current.embedding, e)) {
    if (e.provider === '') {
      await setEmbedder({ provider: '', model: '', dimensions: 0 })
    } else {
      // The size of the vectors comes from one probe text, as the
      // section's "Test" finds it.
      const asked = { provider: e.provider, model: e.provider === TOOLKIT ? '' : e.model.trim(), dimensions: 0 }
      const { dimensions } = await testEmbedder(asked)
      await setEmbedder({ ...asked, dimensions })
    }
  }
  const l = choices.light_model
  if (changed(current.light_model, l) && !lightModelFollowsToolkit(current, choices)) {
    await setLightModelChoice(
      l.provider === '' || l.provider === TOOLKIT
        ? { provider: l.provider, model: '' }
        : { provider: l.provider, model: l.model.trim() },
    )
  }
  await completeSetup()
}
