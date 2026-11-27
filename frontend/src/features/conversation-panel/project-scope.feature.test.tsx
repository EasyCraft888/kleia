import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ConversationPanel } from './components/ConversationPanel'

// Kleia's side: the conversation's settings, its scope set by its project.
const backend = vi.hoisted(() => {
  const state = { scope: '', calls: [] as string[] }
  return {
    state,
    settings: {
      Get: () =>
        Promise.resolve({
          permissions: [],
          contaminatedGrants: [],
          instructions: '',
          custom: true,
          scope: state.scope,
          scopeMissing: false,
          scopeFromProject: true,
        }),
      Scopes: () =>
        Promise.resolve([
          { id: 's-all', name: 'Everything', default: true },
          { id: 's-apollo', name: 'Apollo', default: false },
        ]),
      Tools: () => Promise.resolve([]),
      SetScope: (id: string, scope: string) => {
        state.calls.push(`scope ${id} ${scope}`)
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

const feature = await loadFeature('./project-scope.feature')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let conversation = ''
  BeforeEachScenario(() => {
    backend.state.calls = []
    window.localStorage.clear()
    user = userEvent.setup()
  })

  const openSources = async () => {
    render(<ConversationPanel conversationId={conversation} onOpenFile={() => undefined} />)
    await user.click(screen.getByRole('tab', { name: 'Sources' }))
  }
  const shownReadOnly = async (_ctx: unknown, name: string) => {
    const picker = await screen.findByRole<HTMLSelectElement>('combobox', { name: 'Search scope' })
    expect(picker.selectedOptions[0]?.textContent).toBe(name)
    expect(picker).toBeDisabled()
    expect(backend.state.calls).toEqual([])
  }

  Scenario("a project conversation shows its project's scope, read-only", ({ Given, When, Then, And }) => {
    Given('the conversation {string} in a project searching the scope "Apollo"', (_ctx, id: string) => {
      conversation = id
      backend.state.scope = 's-apollo'
    })
    When('I open the Sources tab of the conversation panel', openSources)
    Then('the panel says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    And('the search scope {string} is shown and cannot be changed', shownReadOnly)
  })

  Scenario('a project conversation on the default scope says so', ({ Given, When, Then }) => {
    Given('the conversation {string} in a project searching the default scope "Everything"', (_ctx, id: string) => {
      conversation = id
      backend.state.scope = ''
    })
    When('I open the Sources tab of the conversation panel', openSources)
    Then('the search scope {string} is shown and cannot be changed', shownReadOnly)
  })
})
