import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// The Kleia toolkit in the settings (E38-21), over fakes of the Wails
// ToolkitService (View, Health, Set), TranscriptionService and
// KnowledgeService, as the Go scenarios of features/toolkit/settings.feature
// drive them. Health answers when the scenario resolves it.

interface Health {
  answers: boolean
}

const backend = vi.hoisted(() => {
  const state = {
    capabilities: [] as string[],
    refusal: undefined as { code: string; params: Record<string, string> } | undefined,
    health: undefined as ((h: Health) => void) | undefined,
    healthNow: undefined as Health | undefined,
    toolkitOffer: { id: 'kleia_toolkit', remote: false },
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
    toolkit: {
      View: () =>
        Promise.resolve({
          url: '',
          defaultURL: 'http://127.0.0.1:8765',
          trusted: false,
          remote: false,
          capabilities: state.capabilities,
        }),
      Health: () =>
        state.healthNow === undefined
          ? new Promise<Health>((resolve) => {
              state.health = resolve
            })
          : Promise.resolve(state.healthNow),
      Set: (...args: unknown[]) => {
        state.calls.push(['setToolkit', args])
        const refusal = state.refusal
        return refusal === undefined ? Promise.resolve() : Promise.reject(new Error(refusal.code, { cause: refusal }))
      },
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
          toolkit: state.toolkitOffer,
        }),
      SetProvider: record('setProvider'),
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
          model: { id: 'granite', size: 1, present: true, runtime: true },
          toolkit: state.toolkitOffer,
        }),
      SetEmbedder: record('setEmbedder'),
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

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/toolkitservice', () => backend.toolkit)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/transcriptionservice',
  () => backend.transcription,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice', () => backend.knowledge)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./toolkit.feature')

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

async function openSection(name: string) {
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
}

const openToolkit = async () => {
  await openSection('Kleia toolkit')
  await screen.findByRole('textbox', { name: 'Address' })
}

async function typeAddress(url: string) {
  const box = screen.getByRole('textbox', { name: 'Address' })
  await userEvent.clear(box)
  await userEvent.type(box, url)
}

const save = async () => {
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
}

const statusSays = async (text: string) => {
  await waitFor(() => {
    expect(screen.getByRole('status')).toHaveTextContent(text)
  })
}

const noConsentDialog = () => {
  expect(screen.queryByRole('dialog')).toBeNull()
}

const savedToolkit = (url: string, trusted: boolean, consent: boolean) => async () => {
  await waitFor(() => {
    expect(calls('setToolkit')).toEqual([[{ url, trusted, consent }]])
  })
}

const notSaved = () => {
  expect(calls('setToolkit')).toEqual([])
}

const usedBy =
  (...capabilities: string[]) =>
  () => {
    backend.state.capabilities = capabilities
  }

const clickInDialog = (name: string) => async () => {
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }))
}

const chooseToolkitTranscription = async () => {
  await screen.findByRole('combobox', { name: 'Provider' })
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Provider' }), 'Kleia toolkit')
  await save()
}

const savedTranscription = async () => {
  await waitFor(() => {
    expect(calls('setProvider')).toEqual([[{ provider: 'kleia_toolkit', model: '' }]])
  })
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.calls = []
    backend.state.capabilities = []
    backend.state.refusal = undefined
    backend.state.health = undefined
    backend.state.healthNow = { answers: true }
    backend.state.toolkitOffer = { id: 'kleia_toolkit', remote: false }
  })

  Scenario(
    'the section shows the default address and checks the toolkit without waiting for it',
    ({ Given, When, Then, And }) => {
      Given("the toolkit's health probe has not answered yet", () => {
        backend.state.healthNow = undefined
      })
      When('I open the section "Kleia toolkit"', openToolkit)
      Then('the address field is empty, with "http://127.0.0.1:8765" as placeholder', () => {
        const box = screen.getByRole('textbox', { name: 'Address' })
        expect(box).toHaveValue('')
        expect(box).toHaveAttribute('placeholder', 'http://127.0.0.1:8765')
      })
      And('the status says "Checking whether the toolkit answers…"', async () => {
        await statusSays('Checking whether the toolkit answers…')
      })
      And('the toolkit is not marked trusted', () => {
        expect(screen.getByRole('checkbox', { name: 'Trusted toolkit' })).not.toBeChecked()
      })
      When("the toolkit's health probe answers that the toolkit answers", () => {
        backend.state.health?.({ answers: true })
      })
      Then('the status says "The toolkit answers."', async () => {
        await statusSays('The toolkit answers.')
      })
    },
  )

  Scenario('a toolkit that does not answer is told so', ({ Given, When, Then }) => {
    Given('the toolkit does not answer its health route', () => {
      backend.state.healthNow = { answers: false }
    })
    When('I open the section "Kleia toolkit"', openToolkit)
    Then('the status says "The toolkit does not answer: check that it is running and its address."', async () => {
      await statusSays('The toolkit does not answer: check that it is running and its address.')
    })
  })

  Scenario('an address on this computer is saved with no question', ({ Given, When, And, Then }) => {
    Given('the toolkit is used by "transcription" and "embedding"', usedBy('transcription', 'embedding'))
    When('I open the section "Kleia toolkit"', openToolkit)
    And('I type the address "http://localhost:9000" and click "Save"', async () => {
      await typeAddress('http://localhost:9000')
      await save()
    })
    Then('no dialog asks for a consent', noConsentDialog)
    And(
      'the toolkit is saved at "http://localhost:9000", not trusted, without consent',
      savedToolkit('http://localhost:9000', false, false),
    )
  })

  Scenario(
    'an address off this computer asks one consent naming the capabilities using the toolkit',
    ({ Given, When, And, Then }) => {
      Given('the toolkit is used by "transcription" and "embedding"', usedBy('transcription', 'embedding'))
      When('I open the section "Kleia toolkit"', openToolkit)
      And('I type the address "https://toolkit.example.com" and click "Save"', async () => {
        await typeAddress('https://toolkit.example.com')
        await save()
      })
      Then(
        'the dialog "Send your content to toolkit.example.com?" names "Transcription, Semantic search"',
        async () => {
          const dialog = await screen.findByRole('dialog', { name: 'Send your content to toolkit.example.com?' })
          expect(dialog).toHaveTextContent('Transcription, Semantic search')
        },
      )
      And('the toolkit is not saved', notSaved)
      When('I click "Send to this toolkit" in the dialog', clickInDialog('Send to this toolkit'))
      Then(
        'the toolkit is saved at "https://toolkit.example.com", not trusted, with consent',
        savedToolkit('https://toolkit.example.com', false, true),
      )
    },
  )

  Scenario('cancelling the consent saves nothing', ({ Given, When, And, Then }) => {
    Given('the toolkit is used by "document_analysis"', usedBy('document_analysis'))
    When('I open the section "Kleia toolkit"', openToolkit)
    And('I type the address "https://toolkit.example.com" and click "Save"', async () => {
      await typeAddress('https://toolkit.example.com')
      await save()
      await screen.findByRole('dialog')
    })
    And('I click "Cancel" in the dialog', clickInDialog('Cancel'))
    Then('the toolkit is not saved', async () => {
      await waitFor(noConsentDialog)
      notSaved()
    })
  })

  Scenario('a trusted address off this computer asks no consent', ({ Given, When, And, Then }) => {
    Given('the toolkit is used by "transcription" and "embedding"', usedBy('transcription', 'embedding'))
    When('I open the section "Kleia toolkit"', openToolkit)
    And('I type the address "https://toolkit.example.com", tick "Trusted toolkit" and click "Save"', async () => {
      await typeAddress('https://toolkit.example.com')
      await userEvent.click(screen.getByRole('checkbox', { name: 'Trusted toolkit' }))
      await save()
    })
    Then('no dialog asks for a consent', noConsentDialog)
    And(
      'the toolkit is saved at "https://toolkit.example.com", trusted, without consent',
      savedToolkit('https://toolkit.example.com', true, false),
    )
  })

  Scenario('a refused address shows the translated code', ({ Given, When, And, Then }) => {
    Given('the backend refuses the toolkit address with "settings.invalid_url"', () => {
      backend.state.refusal = { code: 'settings.invalid_url', params: {} }
    })
    When('I open the section "Kleia toolkit"', openToolkit)
    And('I type the address "ftp://toolkit.example.com" and click "Save"', async () => {
      await typeAddress('ftp://toolkit.example.com')
      await save()
    })
    Then('the section shows "The address is not a valid http or https URL."', async () => {
      expect(await screen.findByText('The address is not a valid http or https URL.')).toBeVisible()
    })
  })

  Scenario('transcription chooses the Kleia toolkit with no model', ({ Given, When, And, Then }) => {
    Given('the transcription section offers the Kleia toolkit on this computer', () => {
      backend.state.toolkitOffer = { id: 'kleia_toolkit', remote: false }
    })
    When('I open the section "Transcription"', async () => {
      await openSection('Transcription')
    })
    And('I choose "Kleia toolkit" as the transcription provider and click "Save"', chooseToolkitTranscription)
    Then('no dialog asks for a consent', noConsentDialog)
    And('the transcription is saved with the provider "kleia_toolkit" and no model', savedTranscription)
  })

  Scenario(
    "transcription on a toolkit off this computer asks the consent under the toolkit's name",
    ({ Given, When, And, Then }) => {
      Given('the transcription section offers the Kleia toolkit on another computer', () => {
        backend.state.toolkitOffer = { id: 'kleia_toolkit', remote: true }
      })
      When('I open the section "Transcription"', async () => {
        await openSection('Transcription')
      })
      And('I choose "Kleia toolkit" as the transcription provider and click "Save"', chooseToolkitTranscription)
      Then('the dialog "Send your recordings to Kleia toolkit?" asks for the consent', async () => {
        await screen.findByRole('dialog', { name: 'Send your recordings to Kleia toolkit?' })
        expect(calls('setProvider')).toEqual([])
      })
      When('I click "Send to Kleia toolkit" in the dialog', clickInDialog('Send to Kleia toolkit'))
      Then('the transcription is saved with the provider "kleia_toolkit" and no model', savedTranscription)
    },
  )

  Scenario('semantic search chooses the Kleia toolkit with no model', ({ Given, When, And, Then }) => {
    Given('the semantic search section offers the Kleia toolkit on this computer', () => {
      backend.state.toolkitOffer = { id: 'kleia_toolkit', remote: false }
    })
    When('I open the section "Semantic search"', async () => {
      await openSection('Semantic search')
      await screen.findByRole('radio', { name: 'With a provider' })
    })
    And('I choose the embedding provider "Kleia toolkit" with 8 dimensions and confirm the change', async () => {
      await userEvent.click(screen.getByRole('radio', { name: 'With a provider' }))
      await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Provider' }), 'Kleia toolkit')
      await userEvent.type(screen.getByRole('spinbutton', { name: 'Vector size' }), '8')
      await userEvent.click(screen.getByRole('button', { name: 'Change the engine' }))
      await userEvent.click(
        within(await screen.findByRole('dialog')).getByRole('button', { name: 'Change and reindex' }),
      )
    })
    Then('the embedder is saved with the provider "kleia_toolkit", no model and 8 dimensions', async () => {
      await waitFor(() => {
        expect(calls('setEmbedder')).toEqual([[{ provider: 'kleia_toolkit', model: '', dimensions: 8 }]])
      })
    })
  })
})
