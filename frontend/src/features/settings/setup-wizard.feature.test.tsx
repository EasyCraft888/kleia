import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SettingsView } from './components/SettingsView'
import { SetupWizard } from './components/SetupWizard'

// The setup wizard (E38-15), over fakes of the Wails services the settings
// sections use (SettingsService, ModelService, ToolkitService,
// TranscriptionService, KnowledgeService, DocumentsService,
// LightModelService) and of the
// SetupService, as the Go scenarios of features/settings/setup.feature
// drive them. Every call is recorded, in order.

interface Refusal {
  code: string
  params: Record<string, string>
}

const backend = vi.hoisted(() => {
  const state = {
    answers: true,
    documentsRemote: false,
    // Whether the toolkit advertises a light model (ADR 0098).
    lightAdvertises: false,
    transcriptionRefusal: undefined as Refusal | undefined,
    calls: [] as [string, unknown[]][],
    // The providers and default model of the settings: by default, the
    // provider of the default model passed its connection test (F1-4).
    providers: [] as Record<string, unknown>[],
    defaultModel: '',
    nextTest: undefined as Record<string, unknown> | undefined,
  }
  const record =
    (name: string, answer?: unknown) =>
    (...args: unknown[]) => {
      state.calls.push([name, args])
      return Promise.resolve(answer)
    }
  const types = ['pdf', 'image', 'office', 'ebook']
  return {
    state,
    setup: {
      Status: () => Promise.resolve({ needed: true, completed: false, missing: [] }),
      Complete: record('complete'),
    },
    toolkit: {
      View: () =>
        Promise.resolve({
          url: '',
          defaultURL: 'http://127.0.0.1:8765',
          trusted: false,
          remote: false,
          capabilities: [],
        }),
      Health: () => Promise.resolve({ state: state.answers ? 'ready' : 'unreachable' }),
      Set: record('setToolkit'),
    },
    transcription: {
      View: () =>
        Promise.resolve({
          provider: '',
          model: '',
          language: '',
          providers: [{ id: 'openai', remote: true }],
          ffmpeg: true,
          maxUploadMiB: 25,
          unavailable: '',
          toolkit: { id: 'kleia_toolkit', remote: false },
        }),
      SetProvider: (...args: unknown[]) => {
        state.calls.push(['setProvider', args])
        const refusal = state.transcriptionRefusal
        return refusal === undefined ? Promise.resolve() : Promise.reject(new Error(refusal.code, { cause: refusal }))
      },
      SetLanguage: record('setLanguage'),
    },
    knowledge: {
      Get: () =>
        Promise.resolve({
          sources: [],
          providers: [{ id: 'openai', remote: true }],
          embedder: { provider: '', model: '', dimensions: 0 },
          store: { kind: '', url: '', collection: '', trusted: false, consentedAt: '0001-01-01T00:00:00Z', error: '' },
          progress: { state: 'idle', files: 0, done: 0 },
          toolkit: { id: 'kleia_toolkit', remote: false },
        }),
      TestEmbedder: record('testEmbedder', { dimensions: 8 }),
      SetEmbedder: record('setEmbedder'),
      SetStore: record('setStore'),
    },
    documents: {
      View: () =>
        Promise.resolve({
          provider: '',
          remote: state.documentsRemote,
          consented: false,
          types,
        }),
      SetProvider: record('setDocumentProvider'),
      Consent: record('consent'),
    },
    lightModel: {
      View: () =>
        Promise.resolve({
          provider: '',
          model: '',
          providers: ['openai'],
          toolkitAdvertises: state.lightAdvertises,
          toolkitOffers: false,
          effectiveProvider: '',
          effectiveModel: '',
          switches: {
            suggestions: { on: false, explicit: false },
            titles: { on: false, explicit: false },
            commandSummaries: { on: false, explicit: false },
          },
        }),
      SetChoice: record('setLightModel'),
      SetSwitch: record('setLightModelSwitch'),
    },
    settings: {
      Get: () =>
        Promise.resolve({
          providers: structuredClone(state.providers),
          defaultModel: state.defaultModel,
          permissions: [],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          language: '',
          safeMode: false,
        }),
      Modules: () => Promise.resolve([]),
      SaveProviderKey: record('saveProviderKey'),
      TestProvider: (id: string) => {
        state.calls.push(['testProvider', [id]])
        const test = state.nextTest ?? { ok: true, testedAt: '2026-12-03T10:42:00Z', models: [] }
        const tested = state.providers.find((provider) => provider['id'] === id)
        if (tested !== undefined) {
          tested['lastTest'] = test
        }
        return Promise.resolve(test)
      },
    },
    models: { List: () => Promise.resolve([]) },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/setupservice', () => backend.setup)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/toolkitservice', () => backend.toolkit)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/transcriptionservice',
  () => backend.transcription,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice', () => backend.knowledge)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/documentsservice', () => backend.documents)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lightmodelservice', () => backend.lightModel)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./setup-wizard.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)
const choiceCalls = () =>
  backend.state.calls.filter(([n]) =>
    ['setProvider', 'setDocumentProvider', 'consent', 'setEmbedder', 'testEmbedder', 'setLightModel'].includes(n),
  )

// What the wizard and the settings ask of the app, recorded (a vi.fn is
// cleared between the steps of a scenario).
const asked = { done: 0, guide: [] as string[], setup: 0 }
const done = () => {
  asked.done++
}
const guide = (page: string) => {
  asked.guide.push(page)
}
const openSetup = () => {
  asked.setup++
}

const openWizard = async () => {
  render(<SetupWizard onDone={done} onOpenGuide={guide} />)
  await screen.findByRole('heading', { level: 2, name: 'Your conversation model' })
}

const openCapabilities = async () => {
  await openWizard()
  await userEvent.click(screen.getByRole('button', { name: 'Next' }))
  await screen.findByRole('combobox', { name: 'Transcription' })
}

const click = (name: string) => async () => {
  await userEvent.click(screen.getByRole('button', { name }))
}

const clickInDialog = (name: string) => async () => {
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }))
}

const choose = async (option: string, capability: string, model?: string) => {
  await userEvent.selectOptions(screen.getByRole('combobox', { name: capability }), option)
  if (model !== undefined) {
    await userEvent.type(screen.getByRole('textbox', { name: `Model for ${capability}` }), model)
  }
}

const statusSays = async (text: string) => {
  await waitFor(() => {
    expect(screen.getByRole('status')).toHaveTextContent(text)
  })
}

const threeShow = async (label: string) => {
  await waitFor(() => {
    for (const capability of ['Transcription', 'Documents', 'Semantic search']) {
      const select = screen.getByRole<HTMLSelectElement>('combobox', { name: capability })
      expect(select.selectedOptions[0]).toHaveTextContent(label)
    }
  })
}

const completed = async () => {
  await waitFor(() => {
    expect(calls('complete')).toHaveLength(1)
  })
}

const notCompleted = () => {
  expect(calls('complete')).toEqual([])
}

const noChoice = () => {
  expect(choiceCalls()).toEqual([])
}

const transcriptionSaved = (provider: string, model: string) => async () => {
  await waitFor(() => {
    expect(calls('setProvider')).toEqual([[{ provider, model }]])
  })
}

const documentsSaved = (id: string) => async () => {
  await waitFor(() => {
    expect(calls('setDocumentProvider')).toEqual([[id]])
  })
}

const answers = (on: boolean) => () => {
  backend.state.answers = on
}

const ollama = (lastTest: Record<string, unknown>) => ({
  id: 'ollama',
  kind: 'openai',
  baseUrl: 'http://localhost:11434/v1',
  local: true,
  models: ['qwen2.5:7b'],
  configured: true,
  keyRequired: false,
  lastTest,
})

const passed = { ok: true, testedAt: '2026-12-03T10:42:00Z', models: ['qwen2.5:7b'] }
const failed = {
  ok: false,
  testedAt: '2026-12-03T10:42:00Z',
  models: [],
  error: { code: 'model.unreachable', params: { provider: 'ollama' } },
}

const nextButton = () => screen.getByRole('button', { name: 'Next' })

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
    backend.state.answers = true
    backend.state.documentsRemote = false
    backend.state.lightAdvertises = false
    backend.state.transcriptionRefusal = undefined
    backend.state.providers = [
      { id: 'anthropic', kind: 'anthropic', local: false, models: [], configured: false, keyRequired: true },
      ollama(passed),
    ]
    backend.state.defaultModel = 'ollama/qwen2.5:7b'
    backend.state.nextTest = undefined
    asked.done = 0
    asked.guide = []
    asked.setup = 0
  })

  Scenario('the first step is the providers form of the settings', ({ When, Then, And }) => {
    When('the setup wizard opens', openWizard)
    Then('it shows "Step 1 of 2" and the title "Your conversation model"', () => {
      expect(screen.getByText('Step 1 of 2')).toBeVisible()
      expect(screen.getByRole('heading', { level: 2, name: 'Your conversation model' })).toBeVisible()
    })
    And('it lists the provider "Anthropic" with its API key field', async () => {
      expect(await screen.findByLabelText('API key of Anthropic')).toBeVisible()
    })
    When('I type the key "sk-ant-test-key" for "Anthropic" and save it', async () => {
      await userEvent.type(screen.getByLabelText('API key of Anthropic'), 'sk-ant-test-key')
      await userEvent.click(screen.getByRole('button', { name: 'Save to keychain' }))
    })
    Then('the key is saved for "anthropic" by the settings service', async () => {
      await waitFor(() => {
        expect(calls('saveProviderKey')).toEqual([['anthropic', 'sk-ant-test-key']])
      })
    })
  })

  Scenario('setting it up later saves nothing and records it as completed', ({ When, Then, And }) => {
    When('the setup wizard opens', openWizard)
    And('I click "Set up later"', click('Set up later'))
    Then('the setup is recorded as completed', completed)
    And('the wizard is done', async () => {
      await waitFor(() => {
        expect(asked.done).toBe(1)
      })
    })
    And('no capability choice is saved', noChoice)
  })

  Scenario(
    'the Kleia toolkit is preselected for the three capabilities when it answers',
    ({ Given, When, Then, And }) => {
      Given('the Kleia toolkit answers on this computer', answers(true))
      When('the setup wizard opens and I click "Next"', openCapabilities)
      Then('the status says "The Kleia toolkit answers"', async () => {
        await statusSays('The Kleia toolkit answers')
      })
      And('"Transcription", "Documents" and "Semantic search" show "Kleia toolkit"', async () => {
        await threeShow('Kleia toolkit')
      })
      And('the step says that the semantic index stays on this computer', () => {
        expect(screen.getByText(/The semantic index stays on this computer/)).toBeVisible()
      })
      When('I click "Finish"', click('Finish'))
      Then('no dialog asks for a consent', () => {
        expect(screen.queryByRole('dialog')).toBeNull()
      })
      And(
        'the transcription is saved with the provider "kleia_toolkit" and no model',
        transcriptionSaved('kleia_toolkit', ''),
      )
      And('the documents are saved with the reader "kleia_toolkit"', documentsSaved('kleia_toolkit'))
      And(
        'the embedder is tested then saved with the provider "kleia_toolkit", no model and 8 dimensions',
        async () => {
          await waitFor(() => {
            expect(calls('setEmbedder')).toEqual([[{ provider: 'kleia_toolkit', model: '', dimensions: 8 }]])
          })
          expect(calls('testEmbedder')).toEqual([[{ provider: 'kleia_toolkit', model: '', dimensions: 0 }]])
        },
      )
      And('no vector store is saved', () => {
        expect(calls('setStore')).toEqual([])
      })
      And('the setup is recorded as completed', completed)
      And('the wizard is done', () => {
        expect(asked.done).toBe(1)
      })
    },
  )

  Scenario(
    'a toolkit that does not answer links to the user guide and preselects nothing',
    ({ Given, When, Then, And }) => {
      Given('the Kleia toolkit does not answer', answers(false))
      When('the setup wizard opens and I click "Next"', openCapabilities)
      Then('the status says "The Kleia toolkit does not answer"', async () => {
        await statusSays('The Kleia toolkit does not answer')
      })
      And('"Transcription", "Documents" and "Semantic search" show "Skip: not configured"', async () => {
        await threeShow('Skip: not configured')
      })
      When('I click "Read “Self-hosted toolkit”"', click('Read “Self-hosted toolkit”'))
      Then('the user guide opens on the page "toolkit"', () => {
        expect(asked.guide).toEqual(['toolkit'])
      })
      When('I click "Finish"', click('Finish'))
      Then('no capability choice is saved', noChoice)
      And('the setup is recorded as completed', completed)
    },
  )

  Scenario(
    'a capability skipped stays not configured while the others take the toolkit',
    ({ Given, When, Then, And }) => {
      Given('the Kleia toolkit answers on this computer', answers(true))
      When('the setup wizard opens and I click "Next"', async () => {
        await openCapabilities()
        await threeShow('Kleia toolkit')
      })
      And('I choose "Skip: not configured" for "Semantic search"', async () => {
        await choose('Skip: not configured', 'Semantic search')
      })
      And('I click "Finish"', click('Finish'))
      Then(
        'the transcription is saved with the provider "kleia_toolkit" and no model',
        transcriptionSaved('kleia_toolkit', ''),
      )
      And('the documents are saved with the reader "kleia_toolkit"', documentsSaved('kleia_toolkit'))
      And('no embedder is saved', () => {
        expect(calls('setEmbedder')).toEqual([])
        expect(calls('testEmbedder')).toEqual([])
      })
      And('the setup is recorded as completed', completed)
    },
  )

  Scenario(
    'the light model follows the Kleia toolkit chosen for the other capabilities',
    ({ Given, When, Then, And }) => {
      Given('the Kleia toolkit answers on this computer', answers(true))
      And('the Kleia toolkit advertises a light model', () => {
        backend.state.lightAdvertises = true
      })
      When('the setup wizard opens and I click "Next"', async () => {
        await openCapabilities()
        await threeShow('Kleia toolkit')
      })
      Then('"Light model" shows "Kleia toolkit"', async () => {
        await waitFor(() => {
          const select = screen.getByRole<HTMLSelectElement>('combobox', { name: 'Light model' })
          expect(select.selectedOptions[0]).toHaveTextContent('Kleia toolkit')
        })
      })
      When('I click "Finish"', click('Finish'))
      Then('the setup is recorded as completed', completed)
      And('no light model choice is saved', () => {
        expect(calls('setLightModel')).toEqual([])
      })
    },
  )

  Scenario('without the toolkit, the light model takes a provider and its model', ({ Given, When, Then, And }) => {
    Given('the Kleia toolkit does not answer', answers(false))
    When('the setup wizard opens and I click "Next"', openCapabilities)
    Then('"Light model" shows "Skip: not configured"', async () => {
      await waitFor(() => {
        const select = screen.getByRole<HTMLSelectElement>('combobox', { name: 'Light model' })
        expect(select.selectedOptions[0]).toHaveTextContent('Skip: not configured')
      })
    })
    When('I choose "openai" for "Light model" with the model "gpt-4o-mini"', async () => {
      await choose('openai', 'Light model', 'gpt-4o-mini')
    })
    And('I click "Finish"', click('Finish'))
    Then('no dialog asks for a consent', () => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    And('the light model is saved with the provider "openai" and the model "gpt-4o-mini"', async () => {
      await waitFor(() => {
        expect(calls('setLightModel')).toEqual([[{ provider: 'openai', model: 'gpt-4o-mini' }]])
      })
    })
    And('the setup is recorded as completed', completed)
  })

  Scenario('a third-party provider shows its consent before anything is saved', ({ Given, When, Then, And }) => {
    Given('the Kleia toolkit answers on this computer', answers(true))
    When('the setup wizard opens and I click "Next"', async () => {
      await openCapabilities()
      await threeShow('Kleia toolkit')
    })
    And('I choose "openai" for "Transcription" with the model "whisper-1"', async () => {
      await choose('openai', 'Transcription', 'whisper-1')
    })
    And('I click "Finish"', click('Finish'))
    Then(
      'the dialog "Content leaves this computer" shows the consent "The sound of your recordings and of your dictation is sent to openai."',
      async () => {
        const dialog = await screen.findByRole('dialog', { name: 'Content leaves this computer' })
        expect(
          within(dialog)
            .getAllByRole('listitem')
            .map((li) => li.textContent),
        ).toEqual([
          'The sound of your recordings and of your dictation is sent to openai. The picture of a video stays on this computer.',
        ])
      },
    )
    And('no capability choice is saved', noChoice)
    When('I click "Send and finish" in the dialog', clickInDialog('Send and finish'))
    Then(
      'the transcription is saved with the provider "openai" and the model "whisper-1"',
      transcriptionSaved('openai', 'whisper-1'),
    )
    And('the setup is recorded as completed', completed)
  })

  Scenario('cancelling the consent saves nothing and keeps the wizard open', ({ Given, When, Then, And }) => {
    Given('the Kleia toolkit does not answer', answers(false))
    When('the setup wizard opens and I click "Next"', openCapabilities)
    And('I choose "openai" for "Semantic search" with the model "text-embedding-3-small"', async () => {
      await choose('openai', 'Semantic search', 'text-embedding-3-small')
    })
    And('I click "Finish"', click('Finish'))
    And('I click "Cancel" in the dialog', clickInDialog('Cancel'))
    Then('no capability choice is saved', async () => {
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).toBeNull()
      })
      noChoice()
    })
    And('the setup is not recorded as completed', () => {
      notCompleted()
      expect(asked.done).toBe(0)
    })
  })

  Scenario(
    'a Kleia toolkit on another computer is consented to for the documents before the choice is saved',
    ({ Given, When, Then, And }) => {
      Given('the Kleia toolkit does not answer', answers(false))
      And('the Kleia toolkit is on another computer for the documents', () => {
        backend.state.documentsRemote = true
      })
      When('the setup wizard opens and I click "Next"', openCapabilities)
      And('I choose "Kleia toolkit" for "Documents"', async () => {
        await choose('Kleia toolkit', 'Documents')
      })
      And('I click "Finish"', click('Finish'))
      Then(
        'the dialog "Content leaves this computer" shows the consent "Every document you attach, those the assistant reads and those of your indexed folders will be sent to the Kleia toolkit, outside this computer, so that it reads their text. You are asked once."',
        async () => {
          const dialog = await screen.findByRole('dialog', { name: 'Content leaves this computer' })
          expect(within(dialog).getByRole('listitem')).toHaveTextContent(
            'Every document you attach, those the assistant reads and those of your indexed folders will be sent to the Kleia toolkit, outside this computer, so that it reads their text. You are asked once.',
          )
        },
      )
      When('I click "Send and finish" in the dialog', clickInDialog('Send and finish'))
      Then(
        'the consent to the Kleia toolkit is recorded, then the documents are saved with the reader "kleia_toolkit"',
        async () => {
          await completed()
          expect(choiceCalls()).toEqual([
            ['consent', []],
            ['setDocumentProvider', ['kleia_toolkit']],
          ])
        },
      )
    },
  )

  Scenario(
    'a refused choice shows its translated code and does not complete the setup',
    ({ Given, When, Then, And }) => {
      Given('the Kleia toolkit does not answer', answers(false))
      And('the transcription service refuses the choice with "settings.unknown_provider" for "openai"', () => {
        backend.state.transcriptionRefusal = { code: 'settings.unknown_provider', params: { id: 'openai' } }
      })
      When('the setup wizard opens and I click "Next"', openCapabilities)
      And('I choose "openai" for "Transcription" with the model "whisper-1"', async () => {
        await choose('openai', 'Transcription', 'whisper-1')
      })
      And('I click "Finish"', click('Finish'))
      And('I click "Send and finish" in the dialog', clickInDialog('Send and finish'))
      Then('the wizard shows "The provider “openai” is not configured."', async () => {
        expect(await screen.findByText('The provider “openai” is not configured.')).toBeVisible()
      })
      And('the setup is not recorded as completed', () => {
        notCompleted()
        expect(asked.done).toBe(0)
      })
    },
  )

  Scenario('the wizard speaks French', ({ Given, When, Then }) => {
    Given('the Kleia toolkit answers on this computer', answers(true))
    When('the setup wizard opens in French', async () => {
      renderInLocale(<SetupWizard onDone={done} onOpenGuide={guide} />, 'fr')
      await screen.findByRole('heading', { level: 2, name: 'Votre modèle de conversation' })
    })
    Then('it shows "Étape 1 sur 2" and the title "Votre modèle de conversation"', () => {
      expect(screen.getByText('Étape 1 sur 2')).toBeVisible()
    })
  })

  Scenario('Next waits for a passing test of the provider of the default model', ({ Given, When, Then }) => {
    Given('the default model {string}, whose provider failed its last test', (_ctx, model: string) => {
      backend.state.defaultModel = model
      backend.state.providers = [ollama(failed)]
    })
    When('the setup wizard opens', openWizard)
    Then('{string} is disabled and says {string}', async (_ctx, name: string, hint: string) => {
      const button = await screen.findByRole('button', { name })
      await waitFor(() => {
        expect(button).toBeDisabled()
      })
      expect(button).toHaveAccessibleDescription(hint)
    })
  })

  Scenario('testing the provider in the wizard lets the user go on', ({ Given, And, When, Then }) => {
    Given('the default model {string}, whose provider failed its last test', (_ctx, model: string) => {
      backend.state.defaultModel = model
      backend.state.providers = [ollama(failed)]
    })
    And('the next test of {string} passes', () => {
      backend.state.nextTest = passed
    })
    When(
      'the setup wizard opens and I click {string} in the card {string}',
      async (_ctx, button: string, name: string) => {
        await openWizard()
        const card = await screen.findByRole('region', { name })
        await userEvent.click(within(card).getByRole('button', { name: button }))
      },
    )
    Then('the settings service tested {string} once', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(calls('testProvider')).toEqual([[id]])
      })
    })
    And('{string} is enabled', async () => {
      await waitFor(() => {
        expect(nextButton()).toBeEnabled()
      })
    })
  })

  Scenario('"Set up later" goes on without a passing test', ({ Given, When, Then, And }) => {
    Given('the default model {string}, whose provider failed its last test', (_ctx, model: string) => {
      backend.state.defaultModel = model
      backend.state.providers = [ollama(failed)]
    })
    When('the setup wizard opens and I click {string}', async (_ctx, name: string) => {
      await openWizard()
      await userEvent.click(screen.getByRole('button', { name }))
    })
    Then('the setup is recorded as completed', completed)
    And('the wizard is done', async () => {
      await waitFor(() => {
        expect(asked.done).toBe(1)
      })
    })
    And('no connection test was run', () => {
      expect(calls('testProvider')).toEqual([])
    })
  })

  Scenario('the settings reopen the wizard', ({ When, Then, And }) => {
    When('I open the settings section "General"', async () => {
      render(<SettingsView onOpenSetup={openSetup} />)
      await screen.findByRole('heading', { level: 2, name: 'General' })
    })
    And('I click "Open the setup wizard"', async () => {
      await userEvent.click(await screen.findByRole('button', { name: 'Open the setup wizard' }))
    })
    Then('the settings ask to open the setup wizard', () => {
      expect(asked.setup).toBe(1)
    })
  })
})
