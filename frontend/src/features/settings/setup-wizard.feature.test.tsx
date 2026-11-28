import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SettingsView } from './components/SettingsView'
import { SetupWizard } from './components/SetupWizard'

// The setup wizard (E38-15), over fakes of the Wails services the settings
// sections use (SettingsService, ModelService, ToolkitService,
// TranscriptionService, KnowledgeService, DocumentsService) and of the
// SetupService, as the Go scenarios of features/settings/setup.feature
// drive them. Every call is recorded, in order.

interface Refusal {
  code: string
  params: Record<string, string>
}

const backend = vi.hoisted(() => {
  const state = {
    answers: true,
    modules: [] as { id: string; remote: boolean; state: string; consented: boolean }[],
    transcriptionRefusal: undefined as Refusal | undefined,
    calls: [] as [string, unknown[]][],
  }
  const record =
    (name: string, answer?: unknown) =>
    (...args: unknown[]) => {
      state.calls.push([name, args])
      return Promise.resolve(answer)
    }
  const types = ['pdf', 'image', 'office', 'other']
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
          types: types.map((type) => ({ type, modules: [] })),
          modules: [{ id: 'kleia_toolkit', remote: false, state: 'ready', consented: false }, ...state.modules],
        }),
      SetRoutes: record('setRoutes'),
      Consent: record('consent'),
      Reset: record('reset'),
    },
    settings: {
      Get: () =>
        Promise.resolve({
          providers: [
            { id: 'anthropic', kind: 'anthropic', local: false, models: [], configured: false, keyRequired: true },
          ],
          defaultModel: '',
          permissions: [],
          allowedFolders: [],
          notifications: { native: true, sources: {} },
          budget: { monthlyLimit: 0, currency: 'EUR' },
          language: '',
          safeMode: false,
        }),
      Modules: () => Promise.resolve([]),
      SaveProviderKey: record('saveProviderKey'),
      ProviderModels: () => Promise.resolve([]),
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
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./setup-wizard.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)
const choiceCalls = () =>
  backend.state.calls.filter(([n]) =>
    ['setProvider', 'setRoutes', 'consent', 'setEmbedder', 'testEmbedder'].includes(n),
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

const everyType = (id: string) => ({ pdf: [id], image: [id], office: [id], other: [id] })

const routesSaved = (id: string) => async () => {
  await waitFor(() => {
    expect(calls('setRoutes')).toEqual([[everyType(id)]])
  })
}

const answers = (on: boolean) => () => {
  backend.state.answers = on
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
    backend.state.answers = true
    backend.state.modules = []
    backend.state.transcriptionRefusal = undefined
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

  Scenario('skipping the setup saves nothing and records it as completed', ({ When, Then, And }) => {
    When('the setup wizard opens', openWizard)
    And('I click "Skip the setup"', click('Skip the setup'))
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
      And('every document type is saved with the module "kleia_toolkit"', routesSaved('kleia_toolkit'))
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
      And('every document type is saved with the module "kleia_toolkit"', routesSaved('kleia_toolkit'))
      And('no embedder is saved', () => {
        expect(calls('setEmbedder')).toEqual([])
        expect(calls('testEmbedder')).toEqual([])
      })
      And('the setup is recorded as completed', completed)
    },
  )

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

  Scenario('a remote document module is consented to before the table is saved', ({ Given, When, Then, And }) => {
    Given('the Kleia toolkit does not answer', answers(false))
    And('the remote document module "cloud_ocr" is ready', () => {
      backend.state.modules = [{ id: 'cloud_ocr', remote: true, state: 'ready', consented: false }]
    })
    When('the setup wizard opens and I click "Next"', openCapabilities)
    And('I choose "cloud_ocr" for "Documents"', async () => {
      await choose('cloud_ocr', 'Documents')
    })
    And('I click "Finish"', click('Finish'))
    Then(
      'the dialog "Content leaves this computer" shows the consent "Every document you attach, and those of your indexed folders, will be sent to cloud_ocr, outside this computer, so that it reads its text. You are asked once for this module."',
      async () => {
        const dialog = await screen.findByRole('dialog', { name: 'Content leaves this computer' })
        expect(within(dialog).getByRole('listitem')).toHaveTextContent(
          'Every document you attach, and those of your indexed folders, will be sent to cloud_ocr, outside this computer, so that it reads its text. You are asked once for this module.',
        )
      },
    )
    When('I click "Send and finish" in the dialog', clickInDialog('Send and finish'))
    Then(
      'the consent to the module "cloud_ocr" is recorded, then every document type is saved with the module "cloud_ocr"',
      async () => {
        await completed()
        expect(choiceCalls()).toEqual([
          ['consent', ['cloud_ocr']],
          ['setRoutes', [everyType('cloud_ocr')]],
        ])
      },
    )
  })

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
