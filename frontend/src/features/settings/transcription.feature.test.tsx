import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import en from '@/shared/i18n/locales/en.json'
import { renderInLocale } from '@/shared/i18n/testing'
import type { TranscriptionView } from './api/settings'
import type { SpeechModelNeed, SpeechModelProgress } from './api/speech'
import { TranscriptionSection } from './components/TranscriptionSection'

const speech = vi.hoisted(() => ({
  need: undefined as SpeechModelNeed | undefined,
  listener: undefined as ((p: SpeechModelProgress) => void) | undefined,
  downloads: 0,
}))

vi.mock('./api/speech', () => ({
  speechModelMissing: () => Promise.resolve(speech.need),
  downloadSpeechModel: () => {
    speech.downloads++
    return Promise.resolve()
  },
  cancelSpeechModelDownload: () => Promise.resolve(true),
  onSpeechModel: (l: (p: SpeechModelProgress) => void) => {
    speech.listener = l
    return () => undefined
  },
}))

const feature = await loadFeature('./transcription.feature')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  const saved: TranscriptionView[] = []
  BeforeEachScenario(() => {
    saved.length = 0
    speech.need = undefined
    speech.downloads = 0
  })
  const show = (size: string) => {
    renderInLocale(
      <TranscriptionSection
        transcription={{ language: '', modelSize: size, sizes: ['base', 'small', 'medium'] }}
        onSave={(v) => {
          saved.push(v)
          return Promise.resolve(true)
        }}
      />,
      'en',
    )
  }

  Scenario('the user chooses a larger model', ({ Given, When, Then }) => {
    Given('the transcription settings use the {string} model', (_ctx, size: string) => {
      show(size)
    })
    When('I choose the speech model {string}', async (_ctx, label: string) => {
      await userEvent.click(screen.getByRole('radio', { name: label }))
    })
    Then('the transcription settings are saved with the {string} model', (_ctx, size: string) => {
      expect(saved.at(-1)?.modelSize).toBe(size)
    })
  })

  Scenario('the user downloads the speech model and follows its progress', ({ Given, Then, When, And }) => {
    Given(
      'the speech model {string} is not downloaded, {int} MB from {string}',
      (_ctx, size: string, mb: number, source: string) => {
        speech.need = { modelSize: size, size: mb * 1_000_000, source }
        show(size)
      },
    )
    Then('the section says the model is not downloaded yet', async () => {
      expect(await screen.findByText(/is not downloaded yet/)).toBeInTheDocument()
    })
    When('I click {string}', async (_ctx, name: string) => {
      await userEvent.click(screen.getByRole('button', { name }))
      expect(speech.downloads).toBe(1)
    })
    And('the download reaches {int} %', (_ctx, percent: number) => {
      act(() => {
        speech.listener?.({ state: 'running', percent })
      })
    })
    Then('the progress reads {string}', (_ctx, text: string) => {
      expect(screen.getByRole('progressbar', { name: en.settings.transcription.downloading })).toHaveTextContent(text)
    })
    When('the download is done', () => {
      speech.need = undefined
      act(() => {
        speech.listener?.({ state: 'done' })
      })
    })
    Then('the section says the model is on this computer', async () => {
      await waitFor(() => {
        expect(screen.getByText(en.settings.transcription.installed.replace('{{size}}', 'small'))).toBeInTheDocument()
      })
    })
  })

  Scenario('the user sets the language of the speech', ({ Given, When, Then }) => {
    Given('the transcription settings use the {string} model', (_ctx, size: string) => {
      show(size)
    })
    When('I type the language {string} and save', async (_ctx, language: string) => {
      await userEvent.type(screen.getByLabelText(en.settings.transcription.language), language)
      await userEvent.click(screen.getByRole('button', { name: en.settings.transcription.save }))
    })
    Then('the transcription settings are saved with the language {string}', (_ctx, language: string) => {
      expect(saved.at(-1)).toMatchObject({ language, modelSize: 'small' })
    })
  })
})
