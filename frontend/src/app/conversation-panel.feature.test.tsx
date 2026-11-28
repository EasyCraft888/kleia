import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { App } from './App'

// In-memory backend behind the generated bindings: two conversations, the
// files each one wrote, and the model of each.
const backend = vi.hoisted(() => {
  const state = {
    written: new Map<string, string>(),
    models: new Map<string, string>(),
  }
  const ids: Record<string, string> = { Budget: 'c1', Trip: 'c2' }
  const title = (id: string) => Object.keys(ids).find((name) => ids[name] === id) ?? ''
  return {
    state,
    ids,
    reset() {
      state.written.clear()
      state.models.clear()
    },
    conversations: {
      List: () =>
        Promise.resolve(
          Object.entries(ids).map(([name, id]) => ({
            id,
            title: name,
            pinned: false,
            tainted: false,
            updatedAt: '2026-11-26T09:00:00Z',
          })),
        ),
      Search: () => Promise.resolve([]),
    },
    chat: {
      Open: (id: string) =>
        Promise.resolve({
          id,
          title: title(id),
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [{ role: 'assistant', text: `About ${title(id)}.`, toolCalls: [] }],
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
    },
    files: {
      ConversationFiles: (id: string) => {
        const path = state.written.get(id)
        return Promise.resolve({ files: path === undefined ? [] : [{ path, exists: true }], attachments: [] })
      },
      Preview: (path: string) =>
        Promise.resolve({
          path,
          name: path.slice(path.lastIndexOf('/') + 1),
          size: 5,
          content: 'Plans',
          truncated: false,
          downloaded: false,
        }),
    },
    settings: {
      Get: () => Promise.resolve({ permissions: [], instructions: '', custom: true, scope: '', scopeMissing: false }),
      Tools: () => Promise.resolve([]),
      Scopes: () => Promise.resolve([]),
    },
    models: {
      List: () => Promise.resolve([{ provider: 'anthropic', model: 'claude-sonnet-5-5', local: false }]),
      Selection: (id: string) => {
        const model = state.models.get(id)
        return Promise.resolve(model === undefined ? null : { provider: 'anthropic', model, local: false })
      },
      Usage: () => Promise.resolve({ tokens: 0, cost: 0, currency: 'EUR', unpriced: 0 }),
      SetModel: () => Promise.resolve(),
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice', () => backend.files)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice',
  () => backend.settings,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))

const feature = await loadFeature('./conversation-panel.feature')

const sidePanel = (name: string) => screen.findByRole('complementary', { name })
const written = async () => within(await sidePanel('Conversation')).findByRole('region', { name: 'Files written' })

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  let rendered = false
  BeforeEachScenario(() => {
    window.localStorage.clear()
    user = userEvent.setup()
    rendered = false
  })
  AfterEachScenario(() => {
    backend.reset()
  })

  const openConversation = async (_ctx: unknown, name: string) => {
    if (!rendered) {
      render(<App />)
      rendered = true
    }
    const nav = await screen.findByRole('navigation', { name: 'Sidebar' })
    await user.click(await within(nav).findByRole('button', { name: new RegExp(`^${name}`) }))
    await screen.findByText(`About ${name}.`)
  }
  // The header's toggle is the button with aria-pressed: the help panel
  // lists a guide page of the same name.
  const clickInHeader = async (_ctx: unknown, name: string) => {
    const toggle = screen.getAllByRole('button', { name }).find((b) => b.hasAttribute('aria-pressed'))
    if (toggle === undefined) throw new Error(`no header toggle named ${name}`)
    await user.click(toggle)
  }
  const showsTab = async (_ctx: unknown, title: string, tab: string) => {
    const panel = await sidePanel(title)
    expect(within(panel).getByRole('tab', { name: tab })).toHaveAttribute('aria-selected', 'true')
  }
  const panelShown = async (_ctx: unknown, title: string) => {
    expect(await sidePanel(title)).toBeVisible()
  }
  const listsWritten = async (_ctx: unknown, name: string) => {
    expect(await within(await written()).findByRole('listitem', { name })).toBeVisible()
  }

  Background(({ Given, And }) => {
    Given('the conversation {string} wrote {string}', (_ctx, name: string, path: string) => {
      backend.state.written.set(backend.ids[name] ?? '', path)
    })
    And('the conversation {string} wrote {string}', (_ctx, name: string, path: string) => {
      backend.state.written.set(backend.ids[name] ?? '', path)
    })
  })

  Scenario('the header control opens the panel beside the other views', ({ When, And, Then }) => {
    When('I open the conversation {string}', openConversation)
    And('I click {string} in the header', clickInHeader)
    Then('the side panel {string} shows the tab {string}', showsTab)
    When('I open {string} from the sidebar', async (_ctx, name: string) => {
      const nav = screen.getByRole('navigation', { name: 'Sidebar' })
      await user.click(within(nav).getByRole('button', { name }))
    })
    Then('the side panel {string} is shown', panelShown)
    When('I click {string} in the header', clickInHeader)
    Then('the conversation panel is shown again', async () => {
      await showsTab(undefined, 'Conversation', 'Files')
    })
  })

  Scenario('the panel follows the active conversation', ({ When, And, Then }) => {
    When('I open the conversation {string}', openConversation)
    And('I click {string} in the header', clickInHeader)
    Then('the files written list {string}', listsWritten)
    When('I switch to the conversation {string}', openConversation)
    Then('the files written now list {string}', listsWritten)
  })

  Scenario('a file written opens in the preview', ({ When, And, Then }) => {
    When('I open the conversation {string}', openConversation)
    And('I click {string} in the header', clickInHeader)
    And('I click the file {string}', async (_ctx, name: string) => {
      await user.click(await within(await written()).findByRole('button', { name: `Preview ${name}` }))
    })
    Then('the side panel {string} is shown', panelShown)
  })

  Scenario('the Settings tab holds the model of the conversation', ({ Given, When, And, Then }) => {
    Given('the conversation {string} uses {string}', (_ctx, name: string, model: string) => {
      backend.state.models.set(backend.ids[name] ?? '', model)
    })
    When('I open the conversation {string}', openConversation)
    And('I click {string} in the header', clickInHeader)
    And('I choose the tab {string}', async (_ctx, name: string) => {
      // In jsdom (no layout), a click inside the shell's resizable side
      // panel never reaches the mousedown that selects a Radix tab: the tab
      // is chosen by focusing it, as the keyboard does.
      const tab = within(await sidePanel('Conversation')).getByRole('tab', { name })
      act(() => {
        tab.focus()
      })
    })
    Then('the model selector shows {string}', async (_ctx, model: string) => {
      const panel = await sidePanel('Conversation')
      expect(await within(panel).findByRole('button', { name: new RegExp(`^Model: ${model}`) })).toBeVisible()
    })
  })
})
