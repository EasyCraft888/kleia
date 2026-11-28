import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

interface Source {
  path: string
  kind: string
  files: number
  chunks: number
  excluded?: string[]
}

interface Scope {
  id: string
  name: string
  default: boolean
  sources: Source[]
}

// The store of the section, as KnowledgeService.Get reports it (E38-12):
// kind "" is the local index.
interface StoreState {
  kind: string
  url: string
  collection: string
  trusted: boolean
  // Off this computer and not trusted: ports.LeavesMachine, as the backend
  // decides it.
  remote: boolean
  consentedAt: string
  error: string
}

const LOCAL_STORE: StoreState = vi.hoisted(() => ({
  kind: '',
  url: '',
  collection: '',
  trusted: false,
  remote: false,
  consentedAt: '0001-01-01T00:00:00Z',
  error: '',
}))

const backend = vi.hoisted(() => {
  const state = {
    sources: [] as Source[],
    // The scopes beside the default one, which holds the sources (E23-5).
    scopes: [] as Scope[],
    providers: [] as { id: string; remote: boolean }[],
    // The Kleia toolkit's offer (E45-5): its address, and whether content leaves the computer for it.
    toolkit: undefined as { id: string; remote: boolean; url: string } | undefined,
    embedder: { provider: '', model: '', dimensions: 0 },
    picked: [] as string[],
    test: { dimensions: 0 } as { dimensions: number } | { code: string; params: Record<string, string> },
    store: { ...LOCAL_STORE },
    storeTest: { code: 'knowledge.store_unreachable' } as { ok: true } | { code: string },
    calls: [] as [string, unknown[]][],
    listeners: new Map<string, (event: { data: unknown }) => void>(),
  }
  const record =
    (name: string) =>
    (...args: unknown[]) => {
      state.calls.push([name, args])
      return Promise.resolve()
    }
  return {
    state,
    knowledge: {
      Get: () =>
        Promise.resolve({
          scopes: [{ id: 'default', name: 'Default', default: true, sources: state.sources }, ...state.scopes],
          providers: state.providers,
          embedder: state.embedder,
          store: state.store,
          toolkit: state.toolkit ?? null,
          progress: { state: 'idle', files: 13, done: 13 },
        }),
      Choose: () => {
        state.calls.push(['choose', []])
        return Promise.resolve(state.picked)
      },
      AddScopeSources: record('add'),
      // E25-3: a source kind with no reference (the notes), added to a scope.
      AddScopeKind: record('addKind'),
      RemoveScopeSource: record('remove'),
      CreateScope: (...args: unknown[]) => {
        state.calls.push(['create', args])
        const name = String(args[0]).trim()
        return name === ''
          ? Promise.reject(
              new Error('knowledge.invalid_scope_name', { cause: { code: 'knowledge.invalid_scope_name' } }),
            )
          : Promise.resolve({ id: 'new', name, default: false, sources: [] })
      },
      RenameScope: record('rename'),
      DeleteScope: (...args: unknown[]) => {
        state.calls.push(['delete', args])
        return args[0] === 'default'
          ? Promise.reject(
              new Error('knowledge.default_scope_locked', { cause: { code: 'knowledge.default_scope_locked' } }),
            )
          : Promise.resolve()
      },
      ExcludePaths: record('exclude'),
      IncludePath: record('include'),
      SetEmbedder: record('setEmbedder'),
      SetStore: record('setStore'),
      SetStoreKey: record('setStoreKey'),
      TestStore: (...args: unknown[]) => {
        state.calls.push(['testStore', args])
        const answer = state.storeTest
        return 'code' in answer ? Promise.reject(new Error(answer.code, { cause: answer })) : Promise.resolve()
      },
      TestEmbedder: (...args: unknown[]) => {
        state.calls.push(['testEmbedder', args])
        const answer = state.test
        return 'code' in answer
          ? Promise.reject(new Error(answer.code, { cause: answer }))
          : Promise.resolve({ dimensions: answer.dimensions })
      },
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

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/knowledgeservice', () => backend.knowledge)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/toolkitservice', () => ({
  View: () =>
    Promise.resolve({ url: '', defaultURL: 'http://127.0.0.1:8765', trusted: false, remote: false, capabilities: [] }),
  Health: () => Promise.resolve({ answers: true }),
  Set: () => Promise.resolve(),
}))
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      backend.state.listeners.set(name, listener)
      return () => backend.state.listeners.delete(name)
    },
  },
}))

const feature = await loadFeature('./knowledge.feature')

const REMOTE = 'The content of your indexed files is sent to'

const calls = (name: string) => backend.state.calls.filter(([n]) => n === name).map(([, args]) => args)

function emit(name: string, data: unknown) {
  const listener = backend.state.listeners.get(name)
  if (listener === undefined) {
    throw new Error(`nobody listens to ${name}`)
  }
  act(() => {
    listener({ data })
  })
}

async function openSection() {
  const name = 'Semantic search'
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' })
  await userEvent.click(within(nav).getByRole('button', { name }))
  await screen.findByRole('heading', { level: 2, name })
  await screen.findByRole('heading', { level: 3, name: 'Search scopes' })
}

function sourceRow(path: string): HTMLElement {
  const row = screen.getByText(path).closest('li')
  if (row === null) {
    throw new Error(`no source ${path}`)
  }
  return row
}

describeFeature(feature, ({ Background, Scenario, ScenarioOutline, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.store = { ...LOCAL_STORE }
    backend.state.toolkit = undefined
    backend.state.storeTest = { code: 'knowledge.store_unreachable' }
    backend.state.calls = []
    backend.state.scopes = []
    backend.state.picked = []
    backend.state.embedder = { provider: '', model: '', dimensions: 0 }
    backend.state.test = { dimensions: 0 }
  })

  Background(({ Given, And }) => {
    Given('the indexed sources:', (_ctx, table: Record<'path' | 'kind' | 'files' | 'chunks', string>[]) => {
      backend.state.sources = table.map((r) => ({
        path: r.path,
        kind: r.kind,
        files: Number(r.files),
        chunks: Number(r.chunks),
      }))
    })
    And('the configured providers "openai" (remote) and "lmstudio" (local)', () => {
      backend.state.providers = [
        { id: 'openai', remote: true },
        { id: 'lmstudio', remote: false },
      ]
    })
  })

  Scenario('the sources are listed with their state', ({ When, Then, And }) => {
    When('I open the section "Semantic search"', openSection)
    Then('the source "/Users/me/Notes" shows "12 files, 48 passages"', () => {
      expect(within(sourceRow('/Users/me/Notes')).getByText('12 files, 48 passages')).toBeVisible()
    })
    And('the source "/Users/me/plan.md" shows "1 file, 3 passages"', () => {
      expect(within(sourceRow('/Users/me/plan.md')).getByText('1 file, 3 passages')).toBeVisible()
    })
    And('the source "/Users/me/Old" shows "Not found"', () => {
      expect(within(sourceRow('/Users/me/Old')).getByText('Not found')).toBeVisible()
    })
    And('the source "/Users/me/memo.txt" shows "1 file, 1 passage"', () => {
      expect(within(sourceRow('/Users/me/memo.txt')).getByText('1 file, 1 passage')).toBeVisible()
    })
  })

  Scenario('add files and folders with the native picker', ({ Given, When, And, Then }) => {
    Given('the picker returns "/Users/me/Projects" and "/Users/me/todo.txt"', () => {
      backend.state.picked = ['/Users/me/Projects', '/Users/me/todo.txt']
    })
    When('I open the section "Semantic search"', openSection)
    And('I click "Add files or folders"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Add files or folders' }))
    })
    Then('the sources "/Users/me/Projects" and "/Users/me/todo.txt" are added', async () => {
      await waitFor(() => {
        expect(calls('add')).toEqual([['default', ['/Users/me/Projects', '/Users/me/todo.txt']]])
      })
    })
  })

  Scenario('remove a source', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('I click "Remove /Users/me/Old"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Remove /Users/me/Old' }))
    })
    Then('the source "/Users/me/Old" is removed', async () => {
      await waitFor(() => {
        expect(calls('remove')).toEqual([['default', '/Users/me/Old']])
      })
    })
  })

  Scenario('the indexing progress is shown as it changes', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('the indexer reports 3 of 13 files, now on "/Users/me/Notes/budget.md"', () => {
      emit('knowledge:progress', { state: 'indexing', files: 13, done: 3, current: '/Users/me/Notes/budget.md' })
    })
    Then('the section shows "Indexing: 3 of 13 files."', () => {
      expect(screen.getByText('Indexing: 3 of 13 files.')).toBeVisible()
    })
    And('the section shows "Now: /Users/me/Notes/budget.md"', () => {
      expect(screen.getByText('Now: /Users/me/Notes/budget.md')).toBeVisible()
    })
  })

  Scenario('a failed indexing shows the translated error', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('the indexer fails with the code "knowledge.embedder_unauthorized"', () => {
      emit('knowledge:progress', { state: 'failed', files: 13, done: 3, error: 'knowledge.embedder_unauthorized' })
    })
    Then('the section shows "Indexing stopped."', async () => {
      expect(await screen.findByText('Indexing stopped.')).toBeVisible()
    })
    And('the section shows "The embedding provider refused the API key."', () => {
      expect(screen.getByText('The embedding provider refused the API key.')).toBeVisible()
    })
  })

  Scenario('with no embedder chosen, the section says semantic search is off', ({ When, Then, And }) => {
    When('I open the section "Semantic search"', openSection)
    Then('the embedder "No embedder" is chosen', () => {
      expect(screen.getByRole('radio', { name: 'No embedder' })).toBeChecked()
    })
    And(
      'the section shows "Semantic search is off: nothing is indexed nor searched until you choose an engine."',
      () => {
        expect(
          screen.getByText('Semantic search is off: nothing is indexed nor searched until you choose an engine.'),
        ).toBeVisible()
      },
    )
    And('the section does not mention a search model to download', () => {
      expect(screen.queryByText(/search model/)).toBeNull()
    })
  })

  Scenario('a pass without an embedder points to the settings', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('the indexer fails with the code "embedding.not_configured"', () => {
      emit('knowledge:progress', { state: 'failed', files: 13, done: 0, error: 'embedding.not_configured' })
    })
    Then('the section shows "Indexing stopped."', async () => {
      expect(await screen.findByText('Indexing stopped.')).toBeVisible()
    })
    And(
      'the section shows "No embedding engine is chosen: semantic search is off. Choose one in Settings › Semantic search."',
      () => {
        expect(
          screen.getByText(
            'No embedding engine is chosen: semantic search is off. Choose one in Settings › Semantic search.',
          ),
        ).toBeVisible()
      },
    )
  })

  const chooseProvider = async (provider: string, model: string, size: string) => {
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Provider' }), provider)
    const modelBox = screen.getByRole('textbox', { name: 'Model' })
    await userEvent.clear(modelBox)
    await userEvent.type(modelBox, model)
    const sizeBox = screen.getByRole('spinbutton', { name: 'Vector size' })
    await userEvent.clear(sizeBox)
    if (size !== '') {
      await userEvent.type(sizeBox, size)
    }
  }

  Scenario(
    'choosing a remote provider warns, and changing the engine announces a full reindex',
    ({ When, And, Then }) => {
      When('I open the section "Semantic search"', openSection)
      And('I choose "With a provider"', async () => {
        await userEvent.click(screen.getByRole('radio', { name: 'With a provider' }))
      })
      And('I choose the provider "openai", the model "text-embedding-3-small" and the size 1536', async () => {
        await chooseProvider('openai', 'text-embedding-3-small', '1536')
      })
      Then('the section shows "The content of your indexed files is sent to openai."', () => {
        expect(screen.getByRole('alert')).toHaveTextContent(`${REMOTE} openai.`)
      })
      When('I click "Change the engine"', async () => {
        await userEvent.click(screen.getByRole('button', { name: 'Change the engine' }))
      })
      Then('the dialog "Index everything again?" asks for a confirmation', () => {
        expect(screen.getByRole('dialog', { name: 'Index everything again?' })).toBeVisible()
      })
      And('the embedder is not saved yet', () => {
        expect(calls('setEmbedder')).toEqual([])
      })
      When('I click "Change and reindex"', async () => {
        await userEvent.click(screen.getByRole('button', { name: 'Change and reindex' }))
      })
      Then('the embedder "openai" / "text-embedding-3-small" / 1536 is saved', async () => {
        await waitFor(() => {
          expect(calls('setEmbedder')).toEqual([
            [{ provider: 'openai', model: 'text-embedding-3-small', dimensions: 1536 }],
          ])
        })
      })
    },
  )

  Scenario('a local provider does not warn', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('I choose "With a provider"', async () => {
      await userEvent.click(screen.getByRole('radio', { name: 'With a provider' }))
    })
    And('I choose the provider "lmstudio", the model "nomic-embed-text" and the size 768', async () => {
      await chooseProvider('lmstudio', 'nomic-embed-text', '768')
    })
    Then('the section does not warn that content leaves the computer', () => {
      expect(screen.queryByText(new RegExp(REMOTE))).toBeNull()
    })
  })

  Scenario('choosing no embedder is confirmed too', ({ Given, When, And, Then }) => {
    Given('the embedder is "openai" / "text-embedding-3-small" / 1536', () => {
      backend.state.embedder = { provider: 'openai', model: 'text-embedding-3-small', dimensions: 1536 }
    })
    When('I open the section "Semantic search"', openSection)
    And('I choose "No embedder"', async () => {
      await userEvent.click(screen.getByRole('radio', { name: 'No embedder' }))
    })
    And('I click "Change the engine"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Change the engine' }))
    })
    And('I click "Change and reindex"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Change and reindex' }))
    })
    Then('the embedder "" / "" / 0 is saved', async () => {
      await waitFor(() => {
        expect(calls('setEmbedder')).toEqual([[{ provider: '', model: '', dimensions: 0 }]])
      })
    })
  })

  const sizeField = () => screen.getByRole('spinbutton', { name: 'Vector size' })

  Scenario("testing a provider's model shows its size and fills the empty size field", ({ Given, When, And, Then }) => {
    Given('the provider answers the test with vectors of 1536 values', () => {
      backend.state.test = { dimensions: 1536 }
    })
    When('I open the section "Semantic search"', openSection)
    And('I choose "With a provider"', async () => {
      await userEvent.click(screen.getByRole('radio', { name: 'With a provider' }))
    })
    And('I choose the provider "openai" and the model "text-embedding-3-small", leaving the size empty', async () => {
      await chooseProvider('openai', 'text-embedding-3-small', '')
    })
    And('I click "Test"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Test' }))
    })
    Then('the section shows "This model gives vectors of 1536 values."', async () => {
      expect(await screen.findByText('This model gives vectors of 1536 values.')).toBeVisible()
    })
    And('the size field shows 1536', () => {
      expect(sizeField()).toHaveValue(1536)
    })
    And('the embedder "openai" / "text-embedding-3-small" / 0 was tested', () => {
      expect(calls('testEmbedder')).toEqual([[{ provider: 'openai', model: 'text-embedding-3-small', dimensions: 0 }]])
    })
    And('the embedder is not saved yet', () => {
      expect(calls('setEmbedder')).toEqual([])
    })
  })

  Scenario(
    'a model whose size differs from the size given shows the translated refusal',
    ({ Given, When, And, Then }) => {
      Given(
        'the provider refuses the test with the code "knowledge.embedder_dimensions_mismatch", expecting 1536 and getting 1024',
        () => {
          backend.state.test = {
            code: 'knowledge.embedder_dimensions_mismatch',
            params: { expected: '1536', actual: '1024' },
          }
        },
      )
      When('I open the section "Semantic search"', openSection)
      And('I choose "With a provider"', async () => {
        await userEvent.click(screen.getByRole('radio', { name: 'With a provider' }))
      })
      And('I choose the provider "openai", the model "text-embedding-3-small" and the size 1536', async () => {
        await chooseProvider('openai', 'text-embedding-3-small', '1536')
      })
      And('I click "Test"', async () => {
        await userEvent.click(screen.getByRole('button', { name: 'Test' }))
      })
      Then('the section shows "This model gives vectors of 1024 values, not 1536."', async () => {
        expect(await screen.findByText('This model gives vectors of 1024 values, not 1536.')).toBeVisible()
      })
      And('the size field shows 1536', () => {
        expect(sizeField()).toHaveValue(1536)
      })
    },
  )

  // E38-12: the vector store.
  const LEAVES = 'The content of your indexed files is sent to'
  const storeGroup = () => screen.getByRole('group', { name: 'Vector store' })
  const chooseQdrant = async () => {
    await userEvent.click(within(storeGroup()).getByRole('radio', { name: 'Qdrant' }))
  }
  const enterStore = async (address: string, key: string, collection: string) => {
    const group = storeGroup()
    const addressBox = within(group).getByRole('textbox', { name: 'Address' })
    await userEvent.clear(addressBox)
    await userEvent.type(addressBox, address)
    const keyBox = within(group).getByLabelText('API key')
    await userEvent.clear(keyBox)
    await userEvent.type(keyBox, key)
    const collectionBox = within(group).getByRole('textbox', { name: 'Collection' })
    await userEvent.clear(collectionBox)
    await userEvent.type(collectionBox, collection)
  }
  const clickInStore = async (name: string) => {
    await userEvent.click(within(storeGroup()).getByRole('button', { name }))
  }
  const reindexDialog = () => screen.getByRole('dialog', { name: 'Index everything again?' })

  Scenario('choosing a Qdrant on another host asks the consent and announces a full reindex', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('I choose the vector store "Qdrant"', chooseQdrant)
    And(
      'I enter the address "https://qdrant.example.com:6333", the API key "qd-secret-4711" and the collection "notes"',
      async () => {
        await enterStore('https://qdrant.example.com:6333', 'qd-secret-4711', 'notes')
      },
    )
    And('I click "Change the store"', async () => {
      await clickInStore('Change the store')
    })
    Then(
      'the dialog "Index everything again?" says "The content of your indexed files is sent to qdrant.example.com."',
      () => {
        expect(within(reindexDialog()).getByText(`${LEAVES} qdrant.example.com.`)).toBeVisible()
      },
    )
    And('the store is not saved yet', () => {
      expect(calls('setStore')).toEqual([])
      expect(calls('setStoreKey')).toEqual([])
    })
    When('I click "Change and reindex"', async () => {
      await userEvent.click(within(reindexDialog()).getByRole('button', { name: 'Change and reindex' }))
    })
    Then(
      'the store "https://qdrant.example.com:6333" / "notes", not trusted, is saved with the key "qd-secret-4711"',
      async () => {
        await waitFor(() => {
          expect(calls('setStore')).toEqual([
            [{ kind: 'qdrant', url: 'https://qdrant.example.com:6333', collection: 'notes', trusted: false }],
          ])
        })
        expect(calls('setStoreKey')).toEqual([['qd-secret-4711']])
      },
    )
  })

  ScenarioOutline(
    'a Qdrant on this computer or marked trusted announces the reindex without asking the consent',
    ({ When, And, Then }, variables) => {
      When('I open the section "Semantic search"', openSection)
      And('I choose the vector store "Qdrant"', chooseQdrant)
      And('I enter the address "<address>", <trust>', async () => {
        const group = storeGroup()
        const addressBox = within(group).getByRole('textbox', { name: 'Address' })
        await userEvent.clear(addressBox)
        await userEvent.type(addressBox, String(variables['address']))
        if (variables['trust'] === 'marked trusted') {
          await userEvent.click(within(group).getByRole('checkbox', { name: 'Trusted server' }))
        }
      })
      And('I click "Change the store"', async () => {
        await clickInStore('Change the store')
      })
      Then('the dialog "Index everything again?" does not say that content leaves the computer', () => {
        expect(reindexDialog()).toBeVisible()
        expect(within(reindexDialog()).queryByText(new RegExp(LEAVES))).toBeNull()
      })
    },
  )

  Scenario('testing the connection reports it works and saves nothing', ({ Given, When, And, Then }) => {
    Given('the store answers the connection test', () => {
      backend.state.storeTest = { ok: true }
    })
    When('I open the section "Semantic search"', openSection)
    And('I choose the vector store "Qdrant"', chooseQdrant)
    And(
      'I enter the address "https://qdrant.example.com:6333", the API key "qd-secret-4711" and the collection "notes"',
      async () => {
        await enterStore('https://qdrant.example.com:6333', 'qd-secret-4711', 'notes')
      },
    )
    And('I click "Test the connection"', async () => {
      await clickInStore('Test the connection')
    })
    Then('the vector store shows "Connected to the server."', async () => {
      expect(await within(storeGroup()).findByText('Connected to the server.')).toBeVisible()
    })
    And('the connection to "https://qdrant.example.com:6333" / "notes" was tested', () => {
      expect(calls('testStore')).toEqual([
        [expect.objectContaining({ kind: 'qdrant', url: 'https://qdrant.example.com:6333', collection: 'notes' })],
      ])
    })
    And('the store is not saved yet', () => {
      expect(calls('setStore')).toEqual([])
    })
  })

  Scenario('an unreachable store is shown with the store, translated', ({ Given, When, Then, And }) => {
    Given(
      'the vector store is Qdrant at "https://qdrant.example.com:6333" and its last error is "knowledge.store_unreachable"',
      () => {
        backend.state.store = {
          kind: 'qdrant',
          url: 'https://qdrant.example.com:6333',
          collection: 'kleia',
          trusted: false,
          remote: true,
          consentedAt: '2026-11-26T09:00:00Z',
          error: 'knowledge.store_unreachable',
        }
      },
    )
    When('I open the section "Semantic search"', openSection)
    Then('the vector store offers "On this computer (default)" and "Qdrant", "Qdrant" chosen', () => {
      const group = storeGroup()
      expect(within(group).getByRole('radio', { name: 'On this computer (default)' })).not.toBeChecked()
      expect(within(group).getByRole('radio', { name: 'Qdrant' })).toBeChecked()
    })
    And('the vector store shows "The knowledge server is not answering. Check its address and try again."', () => {
      expect(
        within(storeGroup()).getByText('The knowledge server is not answering. Check its address and try again.'),
      ).toBeVisible()
    })
  })
  // E45-5: the Kleia toolkit's index.
  const chooseToolkitStore = async () => {
    await userEvent.click(within(storeGroup()).getByRole('radio', { name: 'Kleia toolkit' }))
  }
  const toolkitAt = (url: string, remote: boolean) => () => {
    backend.state.toolkit = { id: 'kleia_toolkit', remote, url }
  }
  const toolkitStore = (url: string, error: string) => () => {
    backend.state.toolkit = { id: 'kleia_toolkit', remote: false, url }
    backend.state.store = { ...LOCAL_STORE, kind: 'kleia_toolkit', url, error }
  }

  Scenario(
    "choosing the Kleia toolkit's index on another computer asks the consent and announces a full reindex",
    ({ Given, When, And, Then }) => {
      Given(
        'the Kleia toolkit is at "https://toolkit.example.com", on another computer',
        toolkitAt('https://toolkit.example.com', true),
      )
      When('I open the section "Semantic search"', openSection)
      And('I choose the vector store "Kleia toolkit"', chooseToolkitStore)
      Then('the vector store shows "Uses the Kleia toolkit at https://toolkit.example.com."', () => {
        expect(
          within(storeGroup()).getByText(/Uses the Kleia toolkit at https:\/\/toolkit\.example\.com\./),
        ).toBeVisible()
      })
      And('the vector store asks for no address, key or collection', () => {
        const group = storeGroup()
        expect(within(group).queryByRole('textbox', { name: 'Address' })).toBeNull()
        expect(within(group).queryByLabelText('API key')).toBeNull()
        expect(within(group).queryByRole('textbox', { name: 'Collection' })).toBeNull()
      })
      When('I click "Change the store"', async () => {
        await clickInStore('Change the store')
      })
      Then(
        'the dialog "Index everything again?" says "The content of your indexed files is sent to toolkit.example.com."',
        () => {
          expect(within(reindexDialog()).getByText(`${LEAVES} toolkit.example.com.`)).toBeVisible()
        },
      )
      When('I click "Change and reindex"', async () => {
        await userEvent.click(within(reindexDialog()).getByRole('button', { name: 'Change and reindex' }))
      })
      Then("the Kleia toolkit's index is saved, with no address and no key", async () => {
        await waitFor(() => {
          expect(calls('setStore')).toEqual([[{ kind: 'kleia_toolkit', url: '', collection: '', trusted: false }]])
        })
        expect(calls('setStoreKey')).toEqual([])
      })
    },
  )

  Scenario(
    "the Kleia toolkit's index on this computer announces the reindex without asking the consent",
    ({ Given, When, And, Then }) => {
      Given(
        'the Kleia toolkit is at "http://127.0.0.1:8765", on this computer',
        toolkitAt('http://127.0.0.1:8765', false),
      )
      When('I open the section "Semantic search"', openSection)
      And('I choose the vector store "Kleia toolkit"', chooseToolkitStore)
      And('I click "Change the store"', async () => {
        await clickInStore('Change the store')
      })
      Then('the dialog "Index everything again?" does not say that content leaves the computer', () => {
        expect(reindexDialog()).toBeVisible()
        expect(within(reindexDialog()).queryByText(new RegExp(LEAVES))).toBeNull()
      })
    },
  )

  Scenario(
    "testing the Kleia toolkit's index shows a toolkit with no index, translated",
    ({ Given, When, And, Then }) => {
      Given(
        'the Kleia toolkit is at "http://127.0.0.1:8765", on this computer',
        toolkitAt('http://127.0.0.1:8765', false),
      )
      And('the store test answers "knowledge.store_not_hosted"', () => {
        backend.state.storeTest = { code: 'knowledge.store_not_hosted' }
      })
      When('I open the section "Semantic search"', openSection)
      And('I choose the vector store "Kleia toolkit"', chooseToolkitStore)
      And('I click "Test the connection"', async () => {
        await clickInStore('Test the connection')
      })
      Then(
        'the vector store shows "This Kleia toolkit does not host a semantic index. Enable it on the server (see the Kleia toolkit page of the user guide), or choose another store."',
        async () => {
          expect(
            await within(storeGroup()).findByText(
              'This Kleia toolkit does not host a semantic index. Enable it on the server (see the Kleia toolkit page of the user guide), or choose another store.',
            ),
          ).toBeVisible()
        },
      )
      And("the Kleia toolkit's index was tested", () => {
        expect(calls('testStore')).toEqual([[{ kind: 'kleia_toolkit', url: '', collection: '', trusted: false }]])
      })
      And('the store is not saved yet', () => {
        expect(calls('setStore')).toEqual([])
      })
    },
  )

  Scenario("the toolkit's Qdrant refusing its key asks for no key", ({ Given, When, Then, And }) => {
    Given(
      'the vector store is the Kleia toolkit\'s index at "http://127.0.0.1:8765" and its last error is "knowledge.store_unauthorized"',
      toolkitStore('http://127.0.0.1:8765', 'knowledge.store_unauthorized'),
    )
    When('I open the section "Semantic search"', openSection)
    Then(
      'the vector store offers "On this computer (default)", "Qdrant" and "Kleia toolkit", "Kleia toolkit" chosen',
      () => {
        const group = storeGroup()
        expect(within(group).getByRole('radio', { name: 'On this computer (default)' })).not.toBeChecked()
        expect(within(group).getByRole('radio', { name: 'Qdrant' })).not.toBeChecked()
        expect(within(group).getByRole('radio', { name: 'Kleia toolkit' })).toBeChecked()
      },
    )
    And(
      'the vector store shows "The toolkit\'s Qdrant refused the toolkit\'s own key: its operator must check KLEIA_TOOLKIT_QDRANT_API_KEY on the server."',
      () => {
        expect(
          within(storeGroup()).getByText(
            "The toolkit's Qdrant refused the toolkit's own key: its operator must check KLEIA_TOOLKIT_QDRANT_API_KEY on the server.",
          ),
        ).toBeVisible()
      },
    )
  })

  Scenario("the toolkit's address is changed in the Kleia toolkit section", ({ Given, When, Then, And }) => {
    Given(
      'the vector store is the Kleia toolkit\'s index at "http://127.0.0.1:8765" and its last error is ""',
      toolkitStore('http://127.0.0.1:8765', ''),
    )
    When('I open the section "Semantic search"', openSection)
    And('I click "Change it in the Kleia toolkit section"', async () => {
      await clickInStore('Change it in the Kleia toolkit section')
    })
    Then('the section "Kleia toolkit" is shown', async () => {
      expect(await screen.findByRole('heading', { level: 2, name: 'Kleia toolkit' })).toBeVisible()
    })
  })

  const scopeArticle = (name: string) => screen.getByRole('article', { name })
  const workScope = (path: string) => {
    backend.state.scopes = [
      { id: 'work', name: 'Work', default: false, sources: [{ path, kind: 'folder', files: 2, chunks: 4 }] },
    ]
  }

  Scenario('the scopes are listed by name, the default one marked', ({ Given, When, Then, And }) => {
    Given('the scope "Work" holds the folder "/Users/me/Projects"', () => {
      workScope('/Users/me/Projects')
    })
    When('I open the section "Semantic search"', openSection)
    Then('the scope "Default" is marked as the default one', () => {
      expect(within(scopeArticle('Default')).getAllByText('Default')).toHaveLength(2)
      expect(within(scopeArticle('Work')).queryByText('Default')).toBeNull()
    })
    And('the scope "Work" lists the source "/Users/me/Projects"', () => {
      expect(within(scopeArticle('Work')).getByText('/Users/me/Projects')).toBeVisible()
    })
    And(
      'only files, folders, the notes, the conversations, the memory, contacts and emails are offered as sources',
      () => {
        for (const name of ['Default', 'Work']) {
          const scope = within(scopeArticle(name))
          expect(scope.getAllByRole('button', { name: /^Add/ }).map((b) => b.textContent)).toEqual([
            'Add files or folders',
            'Add the notes',
            'Add the conversations',
            'Add the memory',
            'Add contacts',
            'Add emails',
          ])
        }
      },
    )
  })

  Scenario('create a scope', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('I create the scope "Family"', async () => {
      await userEvent.type(screen.getByRole('textbox', { name: 'Name of the new scope' }), 'Family')
      await userEvent.click(screen.getByRole('button', { name: 'Create the scope' }))
    })
    Then('the scope "Family" is created', async () => {
      await waitFor(() => {
        expect(calls('create')).toEqual([['Family']])
      })
      expect(screen.getByRole('textbox', { name: 'Name of the new scope' })).toHaveValue('')
    })
  })

  Scenario('rename a scope', ({ Given, When, And, Then }) => {
    Given('the scope "Work" holds the folder "/Users/me/Projects"', () => {
      workScope('/Users/me/Projects')
    })
    When('I open the section "Semantic search"', openSection)
    And('I rename the scope "Work" to "Office"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Rename Work' }))
      const input = screen.getByRole('textbox', { name: 'New name of Work' })
      await userEvent.clear(input)
      await userEvent.type(input, 'Office')
      await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    })
    Then('the scope "Work" is renamed "Office"', async () => {
      await waitFor(() => {
        expect(calls('rename')).toEqual([['work', 'Office']])
      })
    })
  })

  Scenario('delete a scope', ({ Given, When, And, Then }) => {
    Given('the scope "Work" holds the folder "/Users/me/Projects"', () => {
      workScope('/Users/me/Projects')
    })
    When('I open the section "Semantic search"', openSection)
    And('I click "Delete Work"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Delete Work' }))
    })
    Then('the scope "Work" is deleted', async () => {
      await waitFor(() => {
        expect(calls('delete')).toEqual([['work']])
      })
    })
  })

  Scenario('the default scope cannot be deleted', ({ When, Then, And }) => {
    When('I open the section "Semantic search"', openSection)
    Then('the button "Delete Default" is disabled', () => {
      expect(screen.getByRole('button', { name: 'Delete Default' })).toBeDisabled()
    })
    And('the section shows "The assistant searches this scope. It cannot be deleted."', () => {
      expect(screen.getByText('The assistant searches this scope. It cannot be deleted.')).toBeVisible()
    })
  })

  Scenario('a scope the backend refuses shows the message of its code', ({ When, And, Then }) => {
    When('I open the section "Semantic search"', openSection)
    And('I create the scope " "', async () => {
      await userEvent.type(screen.getByRole('textbox', { name: 'Name of the new scope' }), ' ')
      await userEvent.click(screen.getByRole('button', { name: 'Create the scope' }))
    })
    Then('the section shows "Give the scope a name."', async () => {
      expect(await screen.findByText('Give the scope a name.')).toBeVisible()
    })
  })

  Scenario('add files to another scope than the default one', ({ Given, And, When, Then }) => {
    Given('the scope "Work" holds the folder "/Users/me/Projects"', () => {
      workScope('/Users/me/Projects')
    })
    And('the picker returns "/Users/me/todo.txt"', () => {
      backend.state.picked = ['/Users/me/todo.txt']
    })
    When('I open the section "Semantic search"', openSection)
    And('I click "Add files or folders" in the scope "Work"', async () => {
      await userEvent.click(within(scopeArticle('Work')).getByRole('button', { name: 'Add files or folders' }))
    })
    Then('"/Users/me/todo.txt" is added to the scope "Work"', async () => {
      await waitFor(() => {
        expect(calls('add')).toEqual([['work', ['/Users/me/todo.txt']]])
      })
    })
  })

  Scenario('exclude a folder from a source, and include it again', ({ Given, When, And, Then }) => {
    Given('the picker returns "/Users/me/Notes/private"', () => {
      backend.state.picked = ['/Users/me/Notes/private']
    })
    When('I open the section "Semantic search"', openSection)
    And('I click "Exclude a folder from /Users/me/Notes"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Exclude a folder from /Users/me/Notes' }))
    })
    Then('"/Users/me/Notes/private" is excluded from "/Users/me/Notes" in the default scope', async () => {
      await waitFor(() => {
        expect(calls('exclude')).toEqual([['default', '/Users/me/Notes', ['/Users/me/Notes/private']]])
      })
    })
    Given('the source "/Users/me/Notes" excludes "/Users/me/Archive/2019"', () => {
      backend.state.sources = backend.state.sources.map((s) =>
        s.path === '/Users/me/Notes' ? { ...s, excluded: ['/Users/me/Archive/2019'] } : s,
      )
    })
    When('I open the section "Semantic search" again', async () => {
      cleanup()
      await openSection()
    })
    Then('the section shows "Except /Users/me/Archive/2019"', () => {
      expect(screen.getByText('Except /Users/me/Archive/2019')).toBeVisible()
    })
    When('I click "Include /Users/me/Archive/2019 again"', async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Include /Users/me/Archive/2019 again' }))
    })
    Then('"/Users/me/Archive/2019" is included again in "/Users/me/Notes" of the default scope', async () => {
      await waitFor(() => {
        expect(calls('include')).toEqual([['default', '/Users/me/Notes', '/Users/me/Archive/2019']])
      })
    })
  })

  // E25-3: the notes as a source of a scope.
  const notesDialog = () => screen.getByRole('dialog', { name: 'Add your notes?' })
  const localEmbedder = () => {
    backend.state.embedder = { provider: 'lmstudio', model: 'nomic-embed-text', dimensions: 768 }
  }
  const clickAddNotes = async (name: string) => {
    await userEvent.click(within(scopeArticle(name)).getByRole('button', { name: 'Add the notes' }))
  }
  const notesAdded = async (scope: string) => {
    await waitFor(() => {
      expect(calls('addKind')).toEqual([[scope, 'note']])
    })
  }

  Scenario('the notes are added to a scope at once, with no reference and no rule', ({ Given, And, When, Then }) => {
    Given('the embedder is "lmstudio" / "nomic-embed-text" / 768', localEmbedder)
    And('the scope "Work" holds the notes', () => {
      backend.state.scopes = [
        { id: 'work', name: 'Work', default: false, sources: [{ path: '', kind: 'note', files: 3, chunks: 5 }] },
      ]
    })
    When('I open the section "Semantic search"', openSection)
    And('I click "Add the notes" in the scope "Default"', async () => {
      await clickAddNotes('Default')
    })
    Then('the notes are added to the scope "Default", without a picker nor a confirmation', async () => {
      await notesAdded('default')
      expect(calls('choose')).toEqual([])
      expect(calls('add')).toEqual([])
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    And('the scope "Work" lists the source "Notes", with no folder to exclude', () => {
      const work = within(scopeArticle('Work'))
      expect(work.getByText('Notes')).toBeVisible()
      expect(work.queryByRole('button', { name: /^Exclude a folder from/ })).toBeNull()
    })
    And('the scope "Work" does not offer "Add the notes" again', () => {
      expect(within(scopeArticle('Work')).queryByRole('button', { name: 'Add the notes' })).toBeNull()
    })
  })

  Scenario(
    'adding the notes while the embedder is remote asks for a confirmation first',
    ({ Given, When, And, Then }) => {
      Given('the embedder is "openai" / "text-embedding-3-small" / 1536', () => {
        backend.state.embedder = { provider: 'openai', model: 'text-embedding-3-small', dimensions: 1536 }
      })
      When('I open the section "Semantic search"', openSection)
      And('I click "Add the notes" in the scope "Default"', async () => {
        await clickAddNotes('Default')
      })
      Then('the dialog "Add your notes?" says "Your notes leave for openai."', async () => {
        expect(await screen.findByRole('dialog', { name: 'Add your notes?' })).toBeVisible()
        expect(within(notesDialog()).getByText('Your notes leave for openai.')).toBeVisible()
      })
      And('the notes are not added yet', () => {
        expect(calls('addKind')).toEqual([])
      })
      When('I click "Add the notes" in the dialog', async () => {
        await userEvent.click(within(notesDialog()).getByRole('button', { name: 'Add the notes' }))
      })
      Then('the notes are added to the scope "Default"', async () => {
        await notesAdded('default')
      })
    },
  )

  Scenario(
    'adding the notes while the vector store is remote asks for a confirmation first',
    ({ Given, And, When, Then }) => {
      Given('the embedder is "lmstudio" / "nomic-embed-text" / 768', localEmbedder)
      And('the vector store is Qdrant at "https://qdrant.example.com:6333", not trusted', () => {
        backend.state.store = {
          ...LOCAL_STORE,
          kind: 'qdrant',
          url: 'https://qdrant.example.com:6333',
          collection: 'kleia',
          // What the backend sends for a store off the computer, not trusted.
          remote: true,
          consentedAt: '2026-11-26T09:00:00Z',
        }
      })
      When('I open the section "Semantic search"', openSection)
      And('I click "Add the notes" in the scope "Default"', async () => {
        await clickAddNotes('Default')
      })
      Then('the dialog "Add your notes?" says "Your notes leave for qdrant.example.com."', async () => {
        expect(await screen.findByRole('dialog', { name: 'Add your notes?' })).toBeVisible()
        expect(within(notesDialog()).getByText('Your notes leave for qdrant.example.com.')).toBeVisible()
      })
      And('the notes are not added yet', () => {
        expect(calls('addKind')).toEqual([])
      })
    },
  )

  // E25-2: the progress lists the files not indexed ({ref, code, params}),
  // bounded, with their count.
  Scenario('the files not indexed are listed with their translated reason', ({ When, And, Then }) => {
    const failed = [
      { ref: '/Users/me/Notes/scans.pdf', code: 'knowledge.document_too_large', params: { limit: '32' } },
      { ref: '/Users/me/Notes/report.pdf', code: 'document_analysis.not_configured', params: { type: 'pdf' } },
    ]
    When('I open the section "Semantic search"', openSection)
    And(
      'the indexer reports "/Users/me/Notes/scans.pdf" too large and "/Users/me/Notes/report.pdf" read by no module',
      () => {
        emit('knowledge:progress', { state: 'idle', files: 13, done: 13, failed, failedCount: failed.length })
      },
    )
    Then('the section shows "Not indexed (2)"', async () => {
      expect(await screen.findByText('Not indexed (2)')).toBeVisible()
    })
    const listed = (name: string) => {
      const item = screen.getAllByRole('listitem').find((li) => li.textContent.includes(name))
      if (item === undefined) {
        throw new Error(`${name} is not listed`)
      }
      expect(item).toBeVisible()
      const reason = item.textContent.replace(/\S*\.pdf/g, '').trim()
      expect(reason).not.toBe('')
      for (const { code } of failed) {
        expect(item).not.toHaveTextContent(code)
      }
    }
    And('"scans.pdf" is listed as not indexed, with a translated reason', () => {
      listed('scans.pdf')
    })
    And('"report.pdf" is listed as not indexed, with a translated reason', () => {
      listed('report.pdf')
    })
  })

  // E25-4: the past conversations as a source of a scope.
  const conversationsDialog = () => screen.getByRole('dialog', { name: 'Add your conversations?' })
  const clickAddConversations = async (name: string) => {
    await userEvent.click(within(scopeArticle(name)).getByRole('button', { name: 'Add the conversations' }))
  }
  const conversationsAdded = async (scope: string) => {
    await waitFor(() => {
      expect(calls('addKind')).toEqual([[scope, 'conversation']])
    })
  }

  Scenario(
    'the conversations are added to a scope at once, with no reference and no rule',
    ({ Given, And, When, Then }) => {
      Given('the embedder is "lmstudio" / "nomic-embed-text" / 768', localEmbedder)
      And('the scope "Work" holds the conversations', () => {
        backend.state.scopes = [
          {
            id: 'work',
            name: 'Work',
            default: false,
            sources: [{ path: '', kind: 'conversation', files: 4, chunks: 12 }],
          },
        ]
      })
      When('I open the section "Semantic search"', openSection)
      And('I click "Add the conversations" in the scope "Default"', async () => {
        await clickAddConversations('Default')
      })
      Then('the conversations are added to the scope "Default", without a picker nor a confirmation', async () => {
        await conversationsAdded('default')
        expect(calls('choose')).toEqual([])
        expect(calls('add')).toEqual([])
        expect(screen.queryByRole('dialog')).toBeNull()
      })
      And('the scope "Work" lists the source "Conversations", with no folder to exclude', () => {
        const work = within(scopeArticle('Work'))
        expect(work.getByText('Conversations')).toBeVisible()
        expect(work.queryByRole('button', { name: /^Exclude a folder from/ })).toBeNull()
      })
      And('the scope "Work" does not offer "Add the conversations" again', () => {
        expect(within(scopeArticle('Work')).queryByRole('button', { name: 'Add the conversations' })).toBeNull()
      })
    },
  )

  Scenario(
    'adding the conversations while the embedder is remote asks for a confirmation first',
    ({ Given, When, And, Then }) => {
      Given('the embedder is "openai" / "text-embedding-3-small" / 1536', () => {
        backend.state.embedder = { provider: 'openai', model: 'text-embedding-3-small', dimensions: 1536 }
      })
      When('I open the section "Semantic search"', openSection)
      And('I click "Add the conversations" in the scope "Default"', async () => {
        await clickAddConversations('Default')
      })
      Then('the dialog "Add your conversations?" says "Your conversations leave for openai."', async () => {
        expect(await screen.findByRole('dialog', { name: 'Add your conversations?' })).toBeVisible()
        expect(within(conversationsDialog()).getByText('Your conversations leave for openai.')).toBeVisible()
      })
      And('the conversations are not added yet', () => {
        expect(calls('addKind')).toEqual([])
      })
      When('I click "Add the conversations" in the dialog', async () => {
        await userEvent.click(within(conversationsDialog()).getByRole('button', { name: 'Add the conversations' }))
      })
      Then('the conversations are added to the scope "Default"', async () => {
        await conversationsAdded('default')
      })
    },
  )

  Scenario(
    'adding the conversations while the vector store is remote asks for a confirmation first',
    ({ Given, And, When, Then }) => {
      Given('the embedder is "lmstudio" / "nomic-embed-text" / 768', localEmbedder)
      And('the vector store is Qdrant at "https://qdrant.example.com:6333", not trusted', () => {
        backend.state.store = {
          ...LOCAL_STORE,
          kind: 'qdrant',
          url: 'https://qdrant.example.com:6333',
          collection: 'kleia',
          // What the backend sends for a store off the computer, not trusted.
          remote: true,
          consentedAt: '2026-11-26T09:00:00Z',
        }
      })
      When('I open the section "Semantic search"', openSection)
      And('I click "Add the conversations" in the scope "Default"', async () => {
        await clickAddConversations('Default')
      })
      Then('the dialog "Add your conversations?" says "Your conversations leave for qdrant.example.com."', async () => {
        expect(await screen.findByRole('dialog', { name: 'Add your conversations?' })).toBeVisible()
        expect(
          within(conversationsDialog()).getByText('Your conversations leave for qdrant.example.com.'),
        ).toBeVisible()
      })
      And('the conversations are not added yet', () => {
        expect(calls('addKind')).toEqual([])
      })
    },
  )

  // E25-5: the memory as a source of a scope.
  const memoryDialog = () => screen.getByRole('dialog', { name: 'Add your memory?' })
  const clickAddMemory = async (name: string) => {
    await userEvent.click(within(scopeArticle(name)).getByRole('button', { name: 'Add the memory' }))
  }
  const memoryAdded = async (scope: string) => {
    await waitFor(() => {
      expect(calls('addKind')).toEqual([[scope, 'memory']])
    })
  }

  Scenario('the memory is added to a scope at once, with no reference and no rule', ({ Given, And, When, Then }) => {
    Given('the embedder is "lmstudio" / "nomic-embed-text" / 768', localEmbedder)
    And('the scope "Work" holds the memory', () => {
      backend.state.scopes = [
        { id: 'work', name: 'Work', default: false, sources: [{ path: '', kind: 'memory', files: 4, chunks: 4 }] },
      ]
    })
    When('I open the section "Semantic search"', openSection)
    And('I click "Add the memory" in the scope "Default"', async () => {
      await clickAddMemory('Default')
    })
    Then('the memory is added to the scope "Default", without a picker nor a confirmation', async () => {
      await memoryAdded('default')
      expect(calls('choose')).toEqual([])
      expect(calls('add')).toEqual([])
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    And('the scope "Work" lists the source "Memory", with no folder to exclude', () => {
      const work = within(scopeArticle('Work'))
      expect(work.getByText('Memory')).toBeVisible()
      expect(work.queryByRole('button', { name: /^Exclude a folder from/ })).toBeNull()
    })
    And('the scope "Work" does not offer "Add the memory" again', () => {
      expect(within(scopeArticle('Work')).queryByRole('button', { name: 'Add the memory' })).toBeNull()
    })
  })

  Scenario(
    'adding the memory while the embedder is remote asks for a confirmation first',
    ({ Given, When, And, Then }) => {
      Given('the embedder is "openai" / "text-embedding-3-small" / 1536', () => {
        backend.state.embedder = { provider: 'openai', model: 'text-embedding-3-small', dimensions: 1536 }
      })
      When('I open the section "Semantic search"', openSection)
      And('I click "Add the memory" in the scope "Default"', async () => {
        await clickAddMemory('Default')
      })
      Then('the dialog "Add your memory?" says "Your memories leave for openai."', async () => {
        expect(await screen.findByRole('dialog', { name: 'Add your memory?' })).toBeVisible()
        expect(within(memoryDialog()).getByText('Your memories leave for openai.')).toBeVisible()
      })
      And('the memory is not added yet', () => {
        expect(calls('addKind')).toEqual([])
      })
      When('I click "Add the memory" in the dialog', async () => {
        await userEvent.click(within(memoryDialog()).getByRole('button', { name: 'Add the memory' }))
      })
      Then('the memory is added to the scope "Default"', async () => {
        await memoryAdded('default')
      })
    },
  )

  Scenario(
    'adding the memory while the vector store is remote asks for a confirmation first',
    ({ Given, And, When, Then }) => {
      Given('the embedder is "lmstudio" / "nomic-embed-text" / 768', localEmbedder)
      And('the vector store is Qdrant at "https://qdrant.example.com:6333", not trusted', () => {
        backend.state.store = {
          ...LOCAL_STORE,
          kind: 'qdrant',
          url: 'https://qdrant.example.com:6333',
          collection: 'kleia',
          // What the backend sends for a store off the computer, not trusted.
          remote: true,
          consentedAt: '2026-11-26T09:00:00Z',
        }
      })
      When('I open the section "Semantic search"', openSection)
      And('I click "Add the memory" in the scope "Default"', async () => {
        await clickAddMemory('Default')
      })
      Then('the dialog "Add your memory?" says "Your memories leave for qdrant.example.com."', async () => {
        expect(await screen.findByRole('dialog', { name: 'Add your memory?' })).toBeVisible()
        expect(within(memoryDialog()).getByText('Your memories leave for qdrant.example.com.')).toBeVisible()
      })
      And('the memory is not added yet', () => {
        expect(calls('addKind')).toEqual([])
      })
    },
  )
})
