import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { App } from './App'

// In-memory backend behind the generated bindings: one conversation whose
// assistant turn holds a files tool call, and the files previews.
const backend = vi.hoisted(() => {
  const state: {
    toolCall: Record<string, unknown> | undefined
    files: Map<string, string>
    refused: Map<string, string>
    previewed: string[]
  } = { toolCall: undefined, files: new Map(), refused: new Map(), previewed: [] }
  return {
    state,
    reset() {
      state.toolCall = undefined
      state.files.clear()
      state.refused.clear()
      state.previewed.length = 0
    },
    conversations: {
      List: () =>
        Promise.resolve([
          { id: 'c1', title: 'Budget files', pinned: false, tainted: false, updatedAt: '2026-11-21T09:00:00Z' },
        ]),
      Search: () => Promise.resolve([]),
    },
    chat: {
      Open: () =>
        Promise.resolve({
          id: 'c1',
          title: 'Budget files',
          tainted: false,
          running: false,
          currency: 'EUR',
          messages: [
            { role: 'user', text: 'Find my files' },
            {
              role: 'assistant',
              text: 'Here they are.',
              toolCalls: state.toolCall === undefined ? [] : [state.toolCall],
            },
          ],
        }),
      Send: () => Promise.resolve(),
      Cancel: () => Promise.resolve(true),
    },
    files: {
      // What the side panel does with a file: here, always a text; a
      // refusal is the same as the preview's.
      View: (path: string) => {
        const code = state.refused.get(path)
        if (code !== undefined) {
          return Promise.reject(new Error(code, { cause: JSON.stringify({ code }) }))
        }
        const content = state.files.get(path) ?? ''
        return Promise.resolve({
          path,
          name: path.slice(path.lastIndexOf('/') + 1),
          size: content.length,
          kind: 'text',
        })
      },
      Preview: (path: string) => {
        state.previewed.push(path)
        const code = state.refused.get(path)
        if (code !== undefined) {
          return Promise.reject(new Error(code, { cause: JSON.stringify({ code }) }))
        }
        const content = state.files.get(path) ?? ''
        return Promise.resolve({
          path,
          name: path.slice(path.lastIndexOf('/') + 1),
          size: content.length,
          content,
          truncated: false,
          downloaded: false,
        })
      },
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationservice',
  () => backend.conversations,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice', () => backend.files)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => ({
  Language: () => new Promise(() => undefined),
  SetLanguage: vi.fn(),
}))

const feature = await loadFeature('./files-view.feature')

const meetingSearch = {
  id: 't1',
  name: 'files.search',
  args: { content: 'budget' },
  status: 'success',
  known: true,
  result: '/Users/me/Documents/notes/meeting.txt:3: Budget review on Monday',
  data: [
    {
      path: '/Users/me/Documents/notes/meeting.txt',
      name: 'meeting.txt',
      size: 1200,
      modified: '2026-11-20T12:00:00Z',
      line: 3,
      snippet: 'Budget review on Monday',
    },
  ],
}

const result = (name: string) => screen.findByRole('listitem', { name })
const panel = (name: string) => screen.findByRole('complementary', { name })

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let locale = 'en'
  BeforeEachScenario(() => {
    backend.reset()
    locale = 'en'
    user = userEvent.setup()
  })

  const searched = () => {
    backend.state.toolCall = meetingSearch
  }
  const openConversation = async () => {
    if (isLocale(locale)) {
      renderInLocale(<App />, locale)
    } else {
      render(<App />)
    }
    await user.click(await screen.findByRole('button', { name: /^Budget files/ }))
    await screen.findByText('Here they are.')
  }
  const showsFolderSizeDate = async (_ctx: unknown, name: string, folder: string, size: string, date: string) => {
    const item = within(await result(name))
    for (const text of [folder, size, date]) {
      expect(item.getByText(text)).toBeVisible()
    }
  }
  const clickResult = async (_ctx: unknown, name: string) => {
    await user.click(within(await result(name)).getByRole('button'))
  }

  Scenario('a search lists the files found', ({ Given, When, Then, And }) => {
    Given('a conversation where the assistant searched the files containing {string}', searched)
    When('I open the conversation', openConversation)
    Then('the result {string} shows the folder {string}, {string} and {string}', showsFolderSizeDate)
    And('the result {string} shows line {int}: {string}', async (_ctx, name: string, line: number, snippet: string) => {
      const item = within(await result(name))
      expect(item.getByText(`Line ${String(line)}`)).toBeVisible()
      expect(item.getByText(snippet)).toBeVisible()
    })
  })

  Scenario('clicking a result previews the file in the side panel', ({ Given, When, Then, And }) => {
    Given('a conversation where the assistant searched the files containing {string}', searched)
    And('the file {string} reads {string}', (_ctx, path: string, content: string) => {
      backend.state.files.set(path, content)
    })
    When('I open the conversation', openConversation)
    And('I click the result {string}', clickResult)
    Then('the side panel {string} shows {string}', async (_ctx, name: string, content: string) => {
      const side = within(await panel(name))
      expect(await side.findByText(content)).toBeVisible()
      expect(backend.state.previewed).toEqual(['/Users/me/Documents/notes/meeting.txt'])
    })
  })

  Scenario('a preview the backend refuses shows its error', ({ Given, When, Then, And }) => {
    Given('a conversation where the assistant searched the files containing {string}', searched)
    And('the preview of {string} is refused with the code {string}', (_ctx, path: string, code: string) => {
      backend.state.refused.set(path, code)
    })
    When('I open the conversation', openConversation)
    And('I click the result {string}', clickResult)
    Then('the side panel {string} shows the error {string}', async (_ctx, name: string, message: string) => {
      const side = within(await panel(name))
      expect(await side.findByRole('alert')).toHaveTextContent(message)
    })
  })

  Scenario('a read previews the file with its notices, as plain text', ({ Given, When, Then, And }) => {
    Given(
      'a conversation where the assistant read the downloaded file {string}, truncated, reading {string}',
      (_ctx, name: string, content: string) => {
        const path = `/Users/me/Downloads/${name}`
        backend.state.toolCall = {
          id: 't1',
          name: 'files.read',
          args: { path },
          status: 'success',
          known: true,
          object: path,
          result: content,
          data: { path, size: 900000, content, truncated: true, downloaded: true },
        }
      },
    )
    When('I open the conversation', openConversation)
    Then('the preview of {string} shows {string} as plain text', async (_ctx, name: string, content: string) => {
      const preview = await screen.findByRole('figure', { name: `Preview of ${name}` })
      expect(within(preview).getByText(content)).toBeVisible()
      // Untrusted content is data: its markup is never rendered.
      expect(preview.querySelector('b')).toBeNull()
    })
    And('the preview says it is truncated', () => {
      expect(within(screen.getByRole('figure')).getByText(/Only the beginning of the file is shown/)).toBeVisible()
    })
    And('the preview is badged {string}', (_ctx, badge: string) => {
      expect(within(screen.getByRole('figure')).getByText(badge)).toBeVisible()
    })
  })

  Scenario('a Markdown file previews rendered, its source one click away', ({ Given, When, Then }) => {
    Given(
      'a conversation where the assistant read the file {string} reading {string}',
      (_ctx, name: string, content: string) => {
        const path = `/Users/me/Documents/${name}`
        backend.state.toolCall = {
          id: 't1',
          name: 'files.read',
          args: { path },
          status: 'success',
          known: true,
          object: path,
          result: content,
          data: { path, size: content.length, content, truncated: false, downloaded: false },
        }
      },
    )
    When('I open the conversation', openConversation)
    Then('the preview of {string} shows {string} in bold', async (_ctx, name: string, text: string) => {
      const preview = await screen.findByRole('figure', { name: `Preview of ${name}` })
      expect(within(preview).getByText(text).tagName).toBe('STRONG')
    })
    When('I switch the preview to {string}', async (_ctx, view: string) => {
      await user.click(within(screen.getByRole('figure')).getByRole('radio', { name: view }))
    })
    Then('the preview of {string} shows {string} as plain text', async (_ctx, name: string, content: string) => {
      const preview = await screen.findByRole('figure', { name: `Preview of ${name}` })
      expect(within(preview).getByText(content)).toBeVisible()
      expect(preview.querySelector('strong')).toBeNull()
    })
  })

  Scenario('a result without usable data keeps the text of the tool block', ({ Given, When, Then, And }) => {
    Given(
      'a conversation where the search of the assistant returned unreadable data and the text {string}',
      (_ctx, text: string) => {
        backend.state.toolCall = { ...meetingSearch, result: text, data: 'not a list' }
      },
    )
    When('I open the conversation', openConversation)
    And('I expand the block {string}', async (_ctx, name: string) => {
      // A built-in tool reads as its action; its details name the tool (F1-8).
      await user.click(await screen.findByRole('button', { name: /^Details of / }))
      expect(await screen.findByText(name)).toBeVisible()
    })
    Then('the result {string} is shown as text', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
      expect(screen.queryByRole('list', { name: /files found/ })).toBeNull()
    })
  })

  Scenario('the files view is translated', ({ Given, When, Then }) => {
    Given(
      'a conversation where the assistant searched the files containing {string}, shown in {string}',
      (_ctx, _query: string, shownIn: string) => {
        searched()
        locale = shownIn
      },
    )
    When('I open the conversation', openConversation)
    Then('the result {string} shows the folder {string}, {string} and {string}', showsFolderSizeDate)
  })
})
