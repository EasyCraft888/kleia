import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// The Kleia toolkit in the settings (E38-21), over fakes of the Wails
// ToolkitService (View, Health, Set), TranscriptionService and
// KnowledgeService, as the Go scenarios of features/toolkit/settings.feature
// and key.feature drive them. Health answers when the scenario resolves it.

interface Health {
  state: string
  serverVersion?: string
  requiredRevision?: number
}

const backend = vi.hoisted(() => {
  const state = {
    capabilities: [] as string[],
    url: '',
    hasKey: false,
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
          url: state.url,
          defaultURL: 'http://127.0.0.1:8765',
          trusted: false,
          remote: state.url !== '',
          capabilities: state.capabilities,
          hasKey: state.hasKey,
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

async function openSection(name: string, onOpenGuide?: (target: string) => void) {
  render(onOpenGuide === undefined ? <SettingsView /> : <SettingsView onOpenGuide={onOpenGuide} />)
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

const typeKeyAndSave = (key: string) => async () => {
  await userEvent.type(screen.getByLabelText('API key'), key)
  await save()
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
    backend.state.url = ''
    backend.state.hasKey = false
    backend.state.refusal = undefined
    backend.state.health = undefined
    backend.state.healthNow = { state: 'ready' }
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
        backend.state.health?.({ state: 'ready' })
      })
      Then('the status says "The toolkit answers."', async () => {
        await statusSays('The toolkit answers.')
      })
    },
  )

  Scenario('a toolkit that does not answer is told so', ({ Given, When, Then }) => {
    Given('the toolkit does not answer its health route', () => {
      backend.state.healthNow = { state: 'unreachable' }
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

  Scenario(
    'the embeddings and the index of the semantic search are one capability of the consent',
    ({ Given, When, And, Then }) => {
      Given('the toolkit is used by "embedding" and "vector_store"', usedBy('embedding', 'vector_store'))
      When('I open the section "Kleia toolkit"', openToolkit)
      And('I type the address "https://toolkit.example.com" and click "Save"', async () => {
        await typeAddress('https://toolkit.example.com')
        await save()
      })
      Then(
        'the dialog "Send your content to toolkit.example.com?" names "Semantic search (embeddings and index)" once',
        async () => {
          const dialog = await screen.findByRole('dialog', { name: 'Send your content to toolkit.example.com?' })
          expect(dialog.textContent.split('Semantic search (embeddings and index)')).toHaveLength(2)
        },
      )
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
    And("no model can be typed: the toolkit's server chooses it", () => {
      expect(screen.queryByRole('textbox', { name: 'Model' })).toBeNull()
      expect(screen.getByText("The toolkit's server chooses its transcription model.")).toBeVisible()
    })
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
  Scenario('a toolkit that refuses the key is told so', ({ Given, When, Then }) => {
    Given('the toolkit answers but refuses the key', () => {
      backend.state.healthNow = { state: 'unauthorized' }
    })
    When('I open the section "Kleia toolkit"', openToolkit)
    Then('the status says "The toolkit answers but refused the key: type its API key and save."', async () => {
      await statusSays('The toolkit answers but refused the key: type its API key and save.')
    })
  })

  Scenario('a key typed is saved with the address', ({ When, Then, And }) => {
    When('I open the section "Kleia toolkit"', openToolkit)
    Then('the key field is empty and says no key is saved', () => {
      expect(screen.getByLabelText('API key')).toHaveValue('')
      expect(screen.getByText(/Only if the toolkit requires one/)).toBeVisible()
      expect(screen.queryByRole('button', { name: 'Clear the key' })).toBeNull()
    })
    When('I type the key "kleia-toolkit-key" and click "Save"', typeKeyAndSave('kleia-toolkit-key'))
    Then('no dialog asks for a consent', noConsentDialog)
    And('the toolkit is saved at its address with the key "kleia-toolkit-key"', async () => {
      await waitFor(() => {
        expect(calls('setToolkit')).toEqual([
          [{ url: '', trusted: false, consent: false, apiKey: 'kleia-toolkit-key' }],
        ])
      })
    })
  })

  Scenario('a saved key is shown as saved and can be cleared', ({ Given, When, Then }) => {
    Given("a key is saved for the toolkit's address", () => {
      backend.state.hasKey = true
    })
    When('I open the section "Kleia toolkit"', openToolkit)
    Then('the section says "A key is saved for this address. Type another one to replace it."', () => {
      expect(screen.getByText('A key is saved for this address. Type another one to replace it.')).toBeVisible()
      expect(screen.getByLabelText('API key')).toHaveValue('')
    })
    When('I click "Clear the key"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Clear the key' }))
    })
    Then('the toolkit key is cleared, the address kept', async () => {
      await waitFor(() => {
        expect(calls('setToolkit')).toEqual([[{ url: '', trusted: false, consent: false, clearKey: true }]])
      })
    })
  })

  Scenario('a key for an http address off this computer is refused under the address', ({ Given, When, And, Then }) => {
    Given('the backend refuses the toolkit address with "settings.insecure_transport"', () => {
      backend.state.refusal = { code: 'settings.insecure_transport', params: { id: 'kleia_toolkit' } }
    })
    When('I open the section "Kleia toolkit"', openToolkit)
    And('I type the address "http://192.168.1.10:8765" and the key "kleia-toolkit-key", and click "Save"', async () => {
      await typeAddress('http://192.168.1.10:8765')
      await userEvent.type(screen.getByLabelText('API key'), 'kleia-toolkit-key')
      await save()
    })
    Then(
      'the address field is followed by "Use https:// to send an API key: over http, a key goes to this computer only."',
      async () => {
        const message = await screen.findByText(
          'Use https:// to send an API key: over http, a key goes to this computer only.',
        )
        const address = screen.getByRole('textbox', { name: 'Address' })
        expect(address.compareDocumentPosition(message) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
        expect(
          message.compareDocumentPosition(screen.getByLabelText('API key')) & Node.DOCUMENT_POSITION_FOLLOWING,
        ).toBeTruthy()
        expect(screen.getAllByRole('alert')).toHaveLength(1)
      },
    )
  })

  Scenario('a new key alone for a toolkit off this computer asks no consent', ({ Given, When, And, Then }) => {
    Given('the toolkit at "https://toolkit.example.com" is used by "transcription"', () => {
      backend.state.url = 'https://toolkit.example.com'
      backend.state.capabilities = ['transcription']
    })
    When('I open the section "Kleia toolkit"', openToolkit)
    And('I type the key "kleia-toolkit-key" and click "Save"', typeKeyAndSave('kleia-toolkit-key'))
    Then('no dialog asks for a consent', noConsentDialog)
    And('the toolkit is saved at "https://toolkit.example.com" with the key "kleia-toolkit-key"', async () => {
      await waitFor(() => {
        expect(calls('setToolkit')).toEqual([
          [{ url: 'https://toolkit.example.com', trusted: false, consent: false, apiKey: 'kleia-toolkit-key' }],
        ])
      })
    })
  })

  Scenario(
    'an outdated toolkit is told so, with its version, the revision needed and how to update it',
    ({ Given, When, Then, And }) => {
      const opened: string[] = []
      Given('the toolkit "0.0.0-old" is older than the API revision 1 this Kleia needs', () => {
        backend.state.healthNow = { state: 'outdated', serverVersion: '0.0.0-old', requiredRevision: 1 }
      })
      When('I open the section "Kleia toolkit" with the user guide at hand', async () => {
        await openSection('Kleia toolkit', (target) => {
          opened.push(target)
        })
      })
      Then('the status says "Your Kleia toolkit is out of date: update it."', async () => {
        await statusSays('Your Kleia toolkit is out of date: update it.')
      })
      And(
        'the section says "Toolkit version 0.0.0-old; this version of Kleia needs API revision 1 or later."',
        async () => {
          expect(
            await screen.findByText('Toolkit version 0.0.0-old; this version of Kleia needs API revision 1 or later.'),
          ).toBeVisible()
        },
      )
      When('I click "How to update the toolkit"', async () => {
        await userEvent.click(screen.getByRole('button', { name: 'How to update the toolkit' }))
      })
      Then('the user guide opens at "toolkit#update-the-toolkit"', () => {
        expect(opened).toEqual(['toolkit#update-the-toolkit'])
      })
    },
  )

  Scenario('an outdated toolkit that reports no version names the revision alone', ({ Given, When, Then }) => {
    Given('a toolkit that reports no version is older than the API revision 1 this Kleia needs', () => {
      backend.state.healthNow = { state: 'outdated', requiredRevision: 1 }
    })
    When('I open the section "Kleia toolkit"', openToolkit)
    Then('the section says "This version of Kleia needs API revision 1 or later."', async () => {
      expect(await screen.findByText('This version of Kleia needs API revision 1 or later.')).toBeVisible()
      expect(screen.queryByRole('button', { name: 'How to update the toolkit' })).toBeNull()
    })
  })
})
