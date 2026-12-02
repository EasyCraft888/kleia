import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { SettingsView } from './components/SettingsView'

// The Documents section over a fake DocumentsService (E38-9, E47-10): View
// returns who reads documents, whether the toolkit is on another computer
// and consented to, and the types it reads; SetProvider and Consent are
// recorded.

const backend = vi.hoisted(() => {
  const state = {
    view: { provider: '', remote: false, consented: false, types: [] as string[] },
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
    documents: {
      View: () => Promise.resolve({ ...state.view }),
      SetProvider: record('setProvider'),
      Consent: record('consent'),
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

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/documentsservice', () => backend.documents)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)

const feature = await loadFeature('./documents.feature')

const TYPES = 'pdf, image, office, ebook'

const toolkit = (remote: boolean, consented: boolean) => () => {
  backend.state.view = { ...backend.state.view, remote, consented, types: TYPES.split(', ') }
}

const reader = (provider: string) => () => {
  backend.state.view = { ...backend.state.view, provider }
}

const openSection = async () => {
  render(<SettingsView />)
  await userEvent.click(await screen.findByRole('button', { name: 'Documents' }))
  await screen.findByRole('status')
}

const click = (name: string) => async () => {
  await userEvent.click(screen.getByRole('button', { name }))
}

const clickInDialog = (name: string) => async () => {
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }))
}

const statusSays = (text: string) => () => {
  expect(screen.getByRole('status')).toHaveTextContent(text)
}

const noDialog = async () => {
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull()
  })
}

const nothingSaved = () => {
  expect(backend.state.calls).toEqual([])
}

const saved = (calls: [string, unknown[]][]) => async () => {
  await waitFor(() => {
    expect(backend.state.calls).toEqual(calls)
  })
}

const dialogNamesTheToolkit = async () => {
  const dialog = await screen.findByRole('dialog', { name: 'Documents leave this computer' })
  expect(dialog).toHaveTextContent('will be sent to the Kleia toolkit, outside this computer')
}

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.state.view = { provider: '', remote: false, consented: false, types: [] }
    backend.state.calls = []
  })

  const local = `the Kleia toolkit is on this computer and reads "${TYPES}"`
  const remoteNew = `the Kleia toolkit is on another computer, never consented to, and reads "${TYPES}"`
  const remoteConsented = `the Kleia toolkit is on another computer, consented to, and reads "${TYPES}"`

  Scenario(
    'with no reader, the section says that nothing reads the documents and names the types the toolkit reads',
    ({ Given, When, Then, And }) => {
      Given(local, toolkit(false, false))
      And('no one reads the documents', reader(''))
      When('I open the section "Documents"', openSection)
      Then(
        'the status says "Nothing reads your documents. The Kleia toolkit can read: PDF, Images, Office, E-books."',
        statusSays('Nothing reads your documents. The Kleia toolkit can read: PDF, Images, Office, E-books.'),
      )
      And('the section offers "Use the Kleia toolkit"', () => {
        expect(screen.getByRole('button', { name: 'Use the Kleia toolkit' })).toBeEnabled()
      })
      And('the section does not offer "Stop reading documents"', () => {
        expect(screen.queryByRole('button', { name: 'Stop reading documents' })).toBeNull()
      })
      And('the section does not say "Leaves this computer"', () => {
        expect(screen.queryByText('Leaves this computer')).toBeNull()
      })
    },
  )

  Scenario(
    'with the toolkit on this computer, "Use the Kleia toolkit" chooses it with no question',
    ({ Given, When, Then, And }) => {
      Given(local, toolkit(false, false))
      And('no one reads the documents', reader(''))
      When('I open the section "Documents"', openSection)
      And('I click "Use the Kleia toolkit"', click('Use the Kleia toolkit'))
      Then('no dialog asks for a consent', noDialog)
      And(
        'the Kleia toolkit is saved as the reader of documents, with no consent recorded',
        saved([['setProvider', ['kleia_toolkit']]]),
      )
    },
  )

  Scenario(
    'once chosen, the section says that the toolkit reads the documents and offers to stop',
    ({ Given, When, Then, And }) => {
      Given(local, toolkit(false, false))
      And('the Kleia toolkit reads the documents', reader('kleia_toolkit'))
      When('I open the section "Documents"', openSection)
      Then(
        'the status says "The Kleia toolkit reads your documents: PDF, Images, Office, E-books."',
        statusSays('The Kleia toolkit reads your documents: PDF, Images, Office, E-books.'),
      )
      And('the section does not offer "Use the Kleia toolkit"', () => {
        expect(screen.queryByRole('button', { name: 'Use the Kleia toolkit' })).toBeNull()
      })
      When('I click "Stop reading documents"', click('Stop reading documents'))
      Then('no one is saved as the reader of documents', saved([['setProvider', ['']]]))
    },
  )

  Scenario(
    'with the toolkit on another computer, "Use the Kleia toolkit" says the documents leave the computer before saving',
    ({ Given, When, Then, And }) => {
      Given(remoteNew, toolkit(true, false))
      And('no one reads the documents', reader(''))
      When('I open the section "Documents"', openSection)
      Then('the section says "Leaves this computer"', () => {
        expect(screen.getByText('Leaves this computer')).toBeVisible()
      })
      When('I click "Use the Kleia toolkit"', click('Use the Kleia toolkit'))
      Then('the dialog "Documents leave this computer" names the Kleia toolkit', dialogNamesTheToolkit)
      And('nothing is saved yet', nothingSaved)
      When('I click "Use the toolkit" in the dialog', clickInDialog('Use the toolkit'))
      Then(
        'the Kleia toolkit is saved as the reader of documents, after the consent to it',
        saved([
          ['consent', []],
          ['setProvider', ['kleia_toolkit']],
        ]),
      )
    },
  )

  Scenario(
    'cancelling the question about the toolkit on another computer saves nothing',
    ({ Given, When, Then, And }) => {
      Given(remoteNew, toolkit(true, false))
      And('no one reads the documents', reader(''))
      When('I open the section "Documents"', openSection)
      And('I click "Use the Kleia toolkit"', click('Use the Kleia toolkit'))
      And('I click "Cancel" in the dialog', clickInDialog('Cancel'))
      Then('no dialog asks for a consent', noDialog)
      And('nothing is saved yet', nothingSaved)
    },
  )

  Scenario('a toolkit on another computer consented once is chosen with no question', ({ Given, When, Then, And }) => {
    Given(remoteConsented, toolkit(true, true))
    And('no one reads the documents', reader(''))
    When('I open the section "Documents"', openSection)
    And('I click "Use the Kleia toolkit"', click('Use the Kleia toolkit'))
    Then('no dialog asks for a consent', noDialog)
    And(
      'the Kleia toolkit is saved as the reader of documents, with no consent recorded',
      saved([['setProvider', ['kleia_toolkit']]]),
    )
  })

  Scenario(
    'a toolkit on another computer chosen without a consent waits for it, and "Give consent" records only the consent',
    ({ Given, When, Then, And }) => {
      Given(remoteNew, toolkit(true, false))
      And('the Kleia toolkit reads the documents', reader('kleia_toolkit'))
      When('I open the section "Documents"', openSection)
      Then(
        'the status says "The Kleia toolkit is chosen, on another computer: it reads nothing until you give your consent."',
        statusSays('The Kleia toolkit is chosen, on another computer: it reads nothing until you give your consent.'),
      )
      When('I click "Give consent"', click('Give consent'))
      Then('the dialog "Documents leave this computer" names the Kleia toolkit', dialogNamesTheToolkit)
      When('I click "Give consent" in the dialog', clickInDialog('Give consent'))
      Then('the consent to the Kleia toolkit is recorded, and nothing else is saved', saved([['consent', []]]))
    },
  )

  Scenario(
    'the consent to a toolkit on another computer says the documents of the indexed folders and the email attachments are sent too',
    ({ Given, When, Then, And }) => {
      Given(remoteNew, toolkit(true, false))
      And('no one reads the documents', reader(''))
      When('I open the section "Documents"', openSection)
      And('I click "Use the Kleia toolkit"', click('Use the Kleia toolkit'))
      Then(
        'the dialog "Documents leave this computer" says the documents of the indexed folders and the email attachments are sent too',
        async () => {
          const dialog = await screen.findByRole('dialog', { name: 'Documents leave this computer' })
          expect(dialog).toHaveTextContent('those of your indexed folders')
          expect(dialog).toHaveTextContent('The attachments of your indexed emails are sent too.')
        },
      )
    },
  )
})
