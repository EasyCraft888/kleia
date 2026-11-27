import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ConversationPanel } from './components/ConversationPanel'

interface Constraints {
  folders?: string[]
  accounts?: string[]
  recipients?: string[]
  outside?: string
}

interface Tool {
  tool: string
  module: string
  level: string
  defaultLevel: string
  differs: boolean
  allowed: string[]
  constraints?: Constraints
  ceilingConstraints?: Constraints
  kinds: string[]
}

// In-memory backend behind the generated bindings of the conversation's
// settings and files.
const backend = vi.hoisted(() => {
  const state = {
    tools: [] as Tool[],
    accounts: [] as string[],
    picked: '',
    pickerFails: false,
    saved: [] as [string, string, Constraints | null][],
    refuse: undefined as { code: string; params: Record<string, string> } | undefined,
  }
  return {
    state,
    settings: {
      Get: () => Promise.resolve({ permissions: [], instructions: '', custom: true, scope: '', scopeMissing: false }),
      Tools: () => Promise.resolve(state.tools),
      Scopes: () => Promise.resolve([]),
      Accounts: () => Promise.resolve(state.accounts),
      PickFolder: () =>
        state.pickerFails
          ? Promise.reject(new Error('internal', { cause: JSON.stringify({ code: 'internal', params: {} }) }))
          : Promise.resolve(state.picked),
      SetToolConstraints: (id: string, tool: string, constraints: Constraints | null) => {
        if (state.refuse !== undefined) {
          return Promise.reject(new Error(state.refuse.code, { cause: JSON.stringify(state.refuse) }))
        }
        state.saved.push([id, tool, constraints])
        return Promise.resolve()
      },
    },
    files: { ConversationFiles: () => Promise.resolve({ files: [], attachments: [] }) },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice',
  () => backend.settings,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice', () => backend.files)

const feature = await loadFeature('./constraints.feature')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let conversation = ''
  BeforeEachScenario(() => {
    backend.state.tools = []
    backend.state.picked = ''
    backend.state.pickerFails = false
    backend.state.saved = []
    backend.state.refuse = undefined
    window.localStorage.clear()
    user = userEvent.setup()
  })

  const tool = (name: string, level: string, extra: Partial<Tool> = {}): Tool => ({
    tool: name,
    module: name.split('.')[0] ?? '',
    level,
    defaultLevel: level,
    differs: false,
    allowed: ['auto', 'confirm', 'forbidden'],
    // The kinds the tool declares, as the backend tells them.
    kinds: name.startsWith('files.') ? ['folders'] : name === 'email.send' ? ['accounts', 'recipients'] : [],
    ...extra,
  })
  const openTab = async () => {
    render(<ConversationPanel conversationId={conversation} onOpenFile={() => undefined} />)
    await user.click(screen.getByRole('tab', { name: 'Permissions' }))
  }
  const editor = (name: string) => screen.getByRole('group', { name: `Edit the constraints of ${name}` })
  // The toggle's name holds its visible count: "1 constraint of files.create".
  const toggleName = (name: string) => new RegExp(`^(Constraints|\\d+ constraints?) of ${name.replace('.', '\\.')}$`)
  const openConstraints = async (_ctx: unknown, name: string) => {
    await openTab()
    await user.click(await screen.findByRole('button', { name: toggleName(name) }))
  }
  const withinFolder = (_ctx: unknown, name: string, level: string, folder: string) => {
    backend.state.tools = [tool(name, level, { ceilingConstraints: { folders: [folder], outside: 'confirm' } })]
  }
  const chooseFolder = async (_ctx: unknown, folder: string) => {
    backend.state.picked = folder
    await user.click(within(editor('files.create')).getByRole('button', { name: 'Choose a folder…' }))
  }
  const savedWith = (kind: keyof Constraints) => async (_ctx: unknown, name: string, id: string, value: string) => {
    await waitFor(() => {
      expect(backend.state.saved).toEqual([[id, name, { [kind]: [value], outside: 'confirm' }]])
    })
  }

  const noConstraints = async (_ctx: unknown, name: string) => {
    await screen.findByRole('listitem', { name })
    expect(screen.queryByRole('button', { name: toggleName(name) })).toBeNull()
  }

  Background(({ Given, And }) => {
    Given('the conversation {string}', (_ctx, id: string) => {
      conversation = id
    })
    And('the email accounts {string} and {string}', (_ctx, a: string, b: string) => {
      backend.state.accounts = [a, b]
    })
  })

  Scenario("narrow the folders of a tool within the user's", ({ Given, When, Then }) => {
    Given("the tool {string} at {string}, the user's rule allowing only the folder {string}", withinFolder)
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    Then('the constraints show {string}', (_ctx, text: string) => {
      expect(within(editor('files.create')).getByText(text)).toBeVisible()
    })
    When('I choose the folder {string} in the native picker', chooseFolder)
    Then('the constraints of {string} in {string} are saved with the folders {string}', savedWith('folders'))
  })

  Scenario("a folder outside the user's is not offered", ({ Given, When, And, Then }) => {
    Given("the tool {string} at {string}, the user's rule allowing only the folder {string}", withinFolder)
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    And('I choose the folder {string} in the native picker', chooseFolder)
    Then('the message {string} is shown', async (_ctx, text: string) => {
      expect(await within(editor('files.create')).findByText(text)).toBeVisible()
    })
    And('no constraint is saved', () => {
      expect(backend.state.saved).toEqual([])
    })
  })

  Scenario("only the user's accounts are offered", ({ Given, When, Then }) => {
    Given(
      "the tool {string} at {string}, the user's rule allowing only the account {string}",
      (_ctx, name: string, level: string, account: string) => {
        backend.state.tools = [tool(name, level, { ceilingConstraints: { accounts: [account], outside: 'confirm' } })]
      },
    )
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    Then('the accounts offered are {string}', async (_ctx, accounts: string) => {
      const group = within(editor('email.send')).getByRole('group', { name: 'Email accounts' })
      await waitFor(() => {
        expect(
          within(group)
            .getAllByRole('checkbox')
            .map((c) => c.getAttribute('aria-label')),
        ).toEqual(accounts.split(', ').map((a) => `Account ${a}`))
      })
    })
    When('I add the recipient {string}', async (_ctx, recipient: string) => {
      await user.type(
        within(editor('email.send')).getByRole('textbox', { name: 'New recipient' }),
        `${recipient}{Enter}`,
      )
    })
    Then('the constraints of {string} in {string} are saved with the recipients {string}', savedWith('recipients'))
  })

  Scenario('remove the constraints of a tool', ({ Given, When, And, Then }) => {
    Given(
      'the tool {string} at {string} inside the folder {string}',
      (_ctx, name: string, level: string, folder: string) => {
        const c = { folders: [folder], outside: 'confirm' }
        backend.state.tools = [tool(name, level, { constraints: c, ceilingConstraints: c })]
      },
    )
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    And('I remove {string}', async (_ctx, value: string) => {
      await user.click(within(editor('files.create')).getByRole('button', { name: `Remove ${value}` }))
    })
    Then('the constraints of {string} in {string} are removed', async (_ctx, name: string, id: string) => {
      await waitFor(() => {
        expect(backend.state.saved).toEqual([[id, name, null]])
      })
    })
  })

  Scenario('a forbidden tool, or one that declares nothing, takes no constraint', ({ Given, When, Then, And }) => {
    Given(
      'the tool {string} at {string} and the tool {string} at {string}',
      (_ctx, a: string, levelA: string, b: string, levelB: string) => {
        backend.state.tools = [tool(a, levelA), tool(b, levelB)]
      },
    )
    When('I open the conversation panel on the tab {string}', openTab)
    Then('{string} offers no constraints', noConstraints)
    And('{string} offers no constraints', noConstraints)
  })

  Scenario('cancelling the native picker changes nothing', ({ Given, When, And, Then }) => {
    Given("the tool {string} at {string}, the user's rule allowing only the folder {string}", withinFolder)
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    And('I cancel the native folder picker', async () => {
      backend.state.picked = ''
      await user.click(within(editor('files.create')).getByRole('button', { name: 'Choose a folder…' }))
    })
    Then('no constraint is saved', () => {
      expect(backend.state.saved).toEqual([])
    })
  })

  Scenario('a failure of the native picker is shown', ({ Given, And, When, Then }) => {
    Given("the tool {string} at {string}, the user's rule allowing only the folder {string}", withinFolder)
    And('the native folder picker fails', () => {
      backend.state.pickerFails = true
    })
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    And('I open the native folder picker', async () => {
      await user.click(within(editor('files.create')).getByRole('button', { name: 'Choose a folder…' }))
    })
    Then('the error {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
  })

  Scenario('a folder is compared without case', ({ Given, When, And, Then }) => {
    Given("the tool {string} at {string}, the user's rule allowing only the folder {string}", withinFolder)
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    And('I choose the folder {string} in the native picker', chooseFolder)
    Then('the constraints of {string} in {string} are saved with the folders {string}', savedWith('folders'))
  })

  Scenario('a refusal of the backend is shown with its message', ({ Given, And, When, Then }) => {
    Given("the tool {string} at {string}, the user's rule allowing only the folder {string}", withinFolder)
    And(
      'the backend refuses the constraints with the code {string} of the kind {string}',
      (_ctx, code: string, kind: string) => {
        backend.state.refuse = { code, params: { pattern: 'files.create', kind } }
      },
    )
    When('I open the constraints of {string} in the Permissions tab', openConstraints)
    And('I choose the folder {string} in the native picker', chooseFolder)
    Then('the error {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
  })
})
