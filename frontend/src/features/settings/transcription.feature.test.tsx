import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// The Wails TranscriptionService (E38-3): View, SetProvider and
// SetLanguage, as the Go acceptance scenarios of
// features/attachments/transcription-settings.feature drive them.
const backend = vi.hoisted(() => {
  const state = {
    providers: [] as { id: string; remote: boolean }[],
    provider: '',
    model: '',
    unavailable: '',
    ffmpeg: true,
    maxUploadMiB: 25,
    calls: [] as [string, unknown[]][],
  }
  const record =
    (name: string) =>
    (...args: unknown[]) => {
      state.calls.push([name, args])
      return Promise.resolve()
    }
  return {
    state,
    transcription: {
      View: () =>
        Promise.resolve({
          provider: state.provider,
          model: state.model,
          language: '',
          providers: state.providers,
          ffmpeg: state.ffmpeg,
          maxUploadMiB: state.maxUploadMiB,
          unavailable: state.unavailable,
        }),
      SetProvider: record('setProvider'),
      SetLanguage: record('setLanguage'),
    },
    settings: {
      Get: () =>
        Promise.resolve({
          providers: [],
          defaultModel: '',
          permissions: [],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          language: '',
          safeMode: false,
        }),
      Modules: () => Promise.resolve([]),
    },
    models: { List: () => Promise.resolve([]) },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/transcriptionservice',
  () => backend.transcription,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./transcription.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

async function openSection() {
  const name = 'Transcription'
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('combobox', { name: 'Provider' })
}

async function chooseAndSave(provider: string, model: string) {
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Provider' }), provider)
  const modelBox = screen.getByRole('textbox', { name: 'Model' })
  await userEvent.clear(modelBox)
  await userEvent.type(modelBox, model)
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
}

async function consentSays(title: string, text: string) {
  const dialog = await screen.findByRole('dialog', { name: title })
  expect(dialog).toHaveTextContent(text)
}

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
    backend.state.provider = ''
    backend.state.model = ''
    backend.state.unavailable = ''
    backend.state.ffmpeg = true
    backend.state.maxUploadMiB = 25
  })

  Background(({ Given }) => {
    Given('the configured providers "openai" (remote) and "lmstudio" (on this computer)', () => {
      backend.state.providers = [
        { id: 'openai', remote: true },
        { id: 'lmstudio', remote: false },
      ]
    })
  })

  Scenario(
    'the section offers no provider and the configured providers, for the attachments and the dictation',
    ({ Given, When, Then, And }) => {
      Given('a system ffmpeg was found', () => {
        backend.state.ffmpeg = true
      })
      When('I open the section "Transcription"', openSection)
      Then('the provider picker offers "None", "openai" and "lmstudio"', () => {
        const options = within(screen.getByRole('combobox', { name: 'Provider' })).getAllByRole('option')
        expect(options.map((o) => o.textContent)).toEqual(['None', 'openai', 'lmstudio'])
      })
      And('the section shows "Recordings you attach and your dictation are transcribed by this choice."', () => {
        expect(
          screen.getByText('Recordings you attach and your dictation are transcribed by this choice.'),
        ).toBeVisible()
      })
      And('the section shows "A system ffmpeg was found."', () => {
        expect(screen.getByText('A system ffmpeg was found.')).toBeVisible()
      })
    },
  )

  Scenario('with no provider chosen, the section says nothing is transcribed', ({ When, Then, And }) => {
    When('I open the section "Transcription"', openSection)
    Then('the provider picker shows "None"', () => {
      expect(screen.getByRole('option', { name: 'None' })).toHaveProperty('selected', true)
    })
    And(
      'the section shows "No provider is chosen: the recordings you attach and your dictation aren’t transcribed."',
      () => {
        expect(
          screen.getByText('No provider is chosen: the recordings you attach and your dictation aren’t transcribed.'),
        ).toBeVisible()
      },
    )
  })

  Scenario(
    'once a provider is chosen, the section no longer says nothing is transcribed',
    ({ Given, When, Then, And }) => {
      Given('the transcription choice is "lmstudio" with the model "whisper-large-v3"', () => {
        backend.state.provider = 'lmstudio'
        backend.state.model = 'whisper-large-v3'
      })
      When('I open the section "Transcription"', openSection)
      Then('the provider picker shows "lmstudio"', () => {
        expect(screen.getByRole('option', { name: 'lmstudio' })).toHaveProperty('selected', true)
      })
      And(
        'the section does not show "No provider is chosen: the recordings you attach and your dictation aren’t transcribed."',
        () => {
          expect(
            screen.queryByText(
              'No provider is chosen: the recordings you attach and your dictation aren’t transcribed.',
            ),
          ).toBeNull()
        },
      )
    },
  )

  Scenario(
    'choosing a remote provider asks for the consent, which says only the sound is sent',
    ({ Given, When, Then, And }) => {
      Given('a system ffmpeg was found', () => {
        backend.state.ffmpeg = true
      })
      And('I opened the section "Transcription"', openSection)
      When('I choose the provider "openai" with the model "whisper-1" and click "Save"', async () => {
        await chooseAndSave('openai', 'whisper-1')
      })
      Then(
        'the dialog "Send your recordings to openai?" says "The sound of your recordings and of your dictation is sent to openai. The picture of a video stays on this computer."',
        async () => {
          await consentSays(
            'Send your recordings to openai?',
            'The sound of your recordings and of your dictation is sent to openai. The picture of a video stays on this computer.',
          )
        },
      )
      And('the transcription choice is not saved yet', () => {
        expect(calls('setProvider')).toEqual([])
      })
    },
  )

  Scenario(
    'without a system ffmpeg, the section says large recordings are refused and the consent says the file is sent',
    ({ Given, When, Then, And }) => {
      Given('no system ffmpeg was found, with an upload limit of 25 MiB', () => {
        backend.state.ffmpeg = false
        backend.state.maxUploadMiB = 25
      })
      And('I opened the section "Transcription"', openSection)
      When('I choose the provider "openai" with the model "whisper-1" and click "Save"', async () => {
        await chooseAndSave('openai', 'whisper-1')
      })
      Then(
        'the section shows "No system ffmpeg found: recordings over 25 MiB will be refused with this provider."',
        () => {
          expect(
            screen.getByText('No system ffmpeg found: recordings over 25 MiB will be refused with this provider.'),
          ).toBeVisible()
        },
      )
      And(
        'the dialog "Send your recordings to openai?" says "The audio or video file of your recordings and of your dictation is sent to openai."',
        async () => {
          await consentSays(
            'Send your recordings to openai?',
            'The audio or video file of your recordings and of your dictation is sent to openai.',
          )
        },
      )
    },
  )

  Scenario('confirming the consent saves the choice', ({ Given, When, Then, And }) => {
    Given('a system ffmpeg was found', () => {
      backend.state.ffmpeg = true
    })
    And('I opened the section "Transcription"', openSection)
    And('I chose the provider "openai" with the model "whisper-1" and clicked "Save"', async () => {
      await chooseAndSave('openai', 'whisper-1')
    })
    When('I click "Send to openai"', async () => {
      await userEvent.click(await screen.findByRole('button', { name: 'Send to openai' }))
    })
    Then('the transcription choice "openai" / "whisper-1" is saved', async () => {
      await waitFor(() => {
        expect(calls('setProvider')).toEqual([[{ provider: 'openai', model: 'whisper-1' }]])
      })
    })
  })

  Scenario('a provider on this computer or marked trusted is saved without asking', ({ Given, When, Then, And }) => {
    Given('a system ffmpeg was found', () => {
      backend.state.ffmpeg = true
    })
    And('I opened the section "Transcription"', openSection)
    When('I choose the provider "lmstudio" with the model "whisper-large-v3" and click "Save"', async () => {
      await chooseAndSave('lmstudio', 'whisper-large-v3')
    })
    Then('no dialog asks for a consent', () => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    And('the transcription choice "lmstudio" / "whisper-large-v3" is saved', async () => {
      await waitFor(() => {
        expect(calls('setProvider')).toEqual([[{ provider: 'lmstudio', model: 'whisper-large-v3' }]])
      })
    })
  })

  Scenario('a chosen provider that is no longer configured is shown as unavailable', ({ Given, When, Then, And }) => {
    Given('the transcription choice is "gone" with the model "whisper-1", which Kleia cannot transcribe with', () => {
      backend.state.provider = 'gone'
      backend.state.model = 'whisper-1'
      backend.state.unavailable = 'settings.unknown_provider'
    })
    When('I open the section "Transcription"', openSection)
    Then('the provider picker shows "gone (unavailable)"', () => {
      expect(screen.getByRole('option', { name: 'gone (unavailable)' })).toHaveProperty('selected', true)
    })
    And('the section shows "The chosen provider gone can’t transcribe for now: choose a provider again."', () => {
      expect(
        screen.getByText('The chosen provider gone can’t transcribe for now: choose a provider again.'),
      ).toBeVisible()
    })
  })
})
