import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { App } from './App'

const FOLDER = '/Users/ada/Documents/Kleia'

// A conversation whose assistant turn holds the tool calls a scenario
// gives it, and the artifact files behind the generated bindings.
const backend = vi.hoisted(() => {
  const state: { toolCalls: Record<string, unknown>[] } = { toolCalls: [] }
  return {
    state,
    reset() {
      state.toolCalls = []
    },
    conversations: {
      List: () =>
        Promise.resolve([
          { id: 'c1', title: 'Quarterly report', pinned: false, tainted: false, updatedAt: '2026-12-01T09:00:00Z' },
        ]),
      Search: () => Promise.resolve([]),
    },
    chat: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'Quarterly report',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [
            { role: 'user', text: 'Write the quarterly report as a Word document' },
            { role: 'assistant', text: 'The report is ready.', toolCalls: state.toolCalls },
          ],
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
    },
    artifacts: {
      Status: (path: string) => Promise.resolve({ path, exists: true, size: 18400 }),
      Open: vi.fn(() => Promise.resolve()),
      ShowInFolder: vi.fn(() => Promise.resolve()),
      ViewToken: vi.fn(() => Promise.resolve('token-1')),
      Hosts: () => Promise.resolve([]),
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/artifactservice', () => backend.artifacts)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))

const feature = await loadFeature('./answers-only-artifacts.feature')

const thread = () => within(screen.getByRole('region', { name: 'Conversation' }))
const toggle = () => screen.getByRole('button', { name: 'Show the steps' })

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    window.localStorage.clear()
    backend.reset()
    user = userEvent.setup()
  })

  /** The header's steps toggle, set as the user sets it. */
  const steps = (shown: boolean) => async () => {
    render(<App />)
    await screen.findByRole('navigation', { name: 'Sidebar' })
    if (!shown) {
      await user.click(toggle())
    }
    expect(toggle()).toHaveAttribute('aria-pressed', String(shown))
  }
  const call = (name: string, args: object, status: string, extra: object = {}) => {
    backend.state.toolCalls.push({
      id: `call-${String(backend.state.toolCalls.length + 1)}`,
      name,
      args,
      status,
      // Built-in tools: they read as their action (F1-8).
      known: true,
      ...extra,
    })
  }
  const ranPython = (_ctx: unknown, _title: string, printed: string) => {
    call('code.run', { code: 'document.save("report.docx")' }, 'success', {
      result: printed,
      data: { code: 'document.save("report.docx")', outcome: 'success', output: printed, value: '', error: '' },
    })
  }
  const madeDocument = (_ctx: unknown, name: string, size: number) => {
    call('artifact.create', { name, kind: 'document' }, 'success', {
      result: `Created ${name}.`,
      data: { id: 'a1', path: `${FOLDER}/${name}`, name, kind: 'document', size },
    })
  }
  const openConversation = async (_ctx: unknown, title: string) => {
    await user.click(await screen.findByRole('button', { name: new RegExp(`^${title}`) }))
    await screen.findByText('Write the quarterly report as a Word document')
  }
  const oneCard = async (_ctx: unknown, name: string, open: string, reveal: string) => {
    await waitFor(() => {
      expect(thread().getAllByText(name)).toHaveLength(1)
    })
    expect(thread().getByText(name)).toBeVisible()
    expect(thread().getAllByRole('button', { name: open })).toHaveLength(1)
    expect(thread().getAllByRole('button', { name: reveal })).toHaveLength(1)
  }
  const nothingOf = (_ctx: unknown, name: string) => {
    expect(thread().queryByText(new RegExp(name.replace('.', '\\.')))).toBeNull()
  }

  Scenario('the card of a document made by code shows, the code does not', ({ Given, And, When, Then }) => {
    Given('the steps are hidden', steps(false))
    And('in {string}, the assistant ran Python that printed {string}', ranPython)
    And('then made the document {string} of {int} bytes', madeDocument)
    When('I open the conversation {string}', openConversation)
    Then('the answer {string} is shown', (_ctx, text: string) => {
      expect(thread().getByText(text)).toBeVisible()
    })
    And('the thread shows one card, {string}, with {string} and {string}', oneCard)
    And(
      'the thread shows no {string} block, no {string} and no {string}',
      (_ctx, name: string, code: string, output: string) => {
        // A step reads as its action (F1-8): no step block at all.
        expect(thread().queryByRole('button', { name: /^Details of / })).toBeNull()
        expect(thread().queryByText(name)).toBeNull()
        expect(thread().queryByRole('region', { name: code })).toBeNull()
        expect(thread().queryByText(output)).toBeNull()
      },
    )
  })

  Scenario('the change line of a page shows when the steps are hidden', ({ Given, And, When, Then }) => {
    Given('the steps are hidden', steps(false))
    And(
      'in {string}, the assistant changed the page {string} of {int} bytes',
      (_ctx, _title: string, name: string, size: number) => {
        call('artifact.update', { name }, 'success', {
          result: `Changed ${name}.`,
          data: { id: 'a1', path: `${FOLDER}/${name}`, name, kind: 'page', size, changed: true },
        })
      },
    )
    When('I open the conversation {string}', openConversation)
    Then('the thread shows {string} with {string}', async (_ctx, line: string, view: string) => {
      expect(await thread().findByText(line)).toBeVisible()
      expect(thread().getByRole('button', { name: view })).toBeEnabled()
    })
    And('the thread shows no {string} block', (_ctx, name: string) => {
      // A step reads as its action (F1-8): no step block at all.
      expect(thread().queryByRole('button', { name: /^Details of / })).toBeNull()
      expect(thread().queryByText(name)).toBeNull()
    })
  })

  Scenario('with the steps shown, the code block and the card both show', ({ Given, And, When, Then }) => {
    Given('the steps are shown', steps(true))
    And('in {string}, the assistant ran Python that printed {string}', ranPython)
    And('then made the document {string} of {int} bytes', madeDocument)
    When('I open the conversation {string}', openConversation)
    Then(
      'the thread shows the {string} block with {string} and {string}',
      async (_ctx, _name: string, code: string, output: string) => {
        // code.run reads as its action (F1-8).
        expect(await thread().findByRole('button', { name: 'Details of Ran code' })).toBeVisible()
        expect(thread().getByRole('region', { name: code })).toBeVisible()
        expect(thread().getByText(output)).toBeVisible()
      },
    )
    And('the thread shows one card, {string}, with {string} and {string}', oneCard)
  })

  Scenario('a failed creation shows no card when the steps are hidden', ({ Given, And, When, Then }) => {
    Given('the steps are hidden', steps(false))
    And('in {string}, the assistant failed to make the document {string}', (_ctx, _title: string, name: string) => {
      call('artifact.create', { name, kind: 'document' }, 'failed', {
        error: { code: 'artifact.write_failed', message: '' },
      })
    })
    And('then made the document {string} of {int} bytes', madeDocument)
    When('I open the conversation {string}', openConversation)
    Then('the thread shows one card, {string}, with {string} and {string}', oneCard)
    And('the thread shows nothing of {string}', nothingOf)
  })

  Scenario('a refused creation shows no card when the steps are hidden', ({ Given, And, When, Then }) => {
    Given('the steps are hidden', steps(false))
    And('in {string}, the creation of the document {string} was refused', (_ctx, _title: string, name: string) => {
      call('artifact.create', { name, kind: 'document' }, 'rejected', {
        error: { code: 'policy.rejected', message: '' },
      })
    })
    And('then made the document {string} of {int} bytes', madeDocument)
    When('I open the conversation {string}', openConversation)
    Then('the thread shows one card, {string}, with {string} and {string}', oneCard)
    And('the thread shows nothing of {string}', nothingOf)
  })
})
