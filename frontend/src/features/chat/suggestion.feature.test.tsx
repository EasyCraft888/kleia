import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { Locale } from '@/shared/i18n/language'
import { ChatView } from './components/ChatView'

const backend = vi.hoisted(() => {
  const listeners = new Set<(event: { data: unknown }) => void>()
  // Mock calls are cleared between steps: the sends are recorded here.
  const sent: string[] = []
  return {
    listeners,
    sent,
    emit(data: object) {
      listeners.forEach((listener) => {
        listener({ data: { conversation: 'c1', ...data } })
      })
    },
    service: {
      Open: vi.fn((id: string) =>
        Promise.resolve({ id, title: '', tainted: false, running: false, messages: [], currency: 'EUR' }),
      ),
      Send: vi.fn((_id: string, text: string) => {
        sent.push(text)
        return Promise.resolve()
      }),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      if (name !== 'agent:event') {
        return () => undefined
      }
      backend.listeners.add(listener)
      return () => backend.listeners.delete(listener)
    },
  },
}))

const feature = await loadFeature('./suggestion.feature')

const field = () => screen.getByRole('textbox', { name: /message|message à l'assistant/i })
/** The composer's live region, which announces the suggestion. */
const liveRegion = () => document.querySelector('[data-slot="textarea"]')?.parentElement?.previousElementSibling

describeFeature(feature, ({ Scenario, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  let rerender: (ui: ReactElement) => void = () => undefined
  // The editing commands the WebView was given.
  let commands: unknown[][] = []
  // Whether the last key was left to the page.
  let leftToPage = false

  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.sent.length = 0
    commands = []
    leftToPage = false
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 5, 10, 0, 0))
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.useRealTimers()
    Reflect.deleteProperty(document, 'execCommand')
  })

  const view = (conversationId: string, skills: { name: string; description: string }[] = []) => (
    <ChatView
      conversationId={conversationId}
      createConversation={() => Promise.resolve(conversationId)}
      onConversationCreated={vi.fn()}
      onShowSources={vi.fn()}
      skills={skills}
    />
  )
  const open = async (locale: Locale = 'en', skills: { name: string; description: string }[] = []) => {
    const rendered = renderInLocale(view('c1', skills), locale)
    rerender = rendered.rerender
    await waitFor(() => {
      expect(backend.service.Open).toHaveBeenCalled()
    })
    act(() => {
      backend.emit({ kind: 'text', text: 'Here is a plan.' })
      backend.emit({ kind: 'finished', usage: { inputTokens: 1, outputTokens: 1 } })
    })
  }
  const arrives = (_ctx: unknown, text: string) => {
    act(() => {
      backend.emit({ kind: 'suggestion', text })
    })
  }
  const withEditingCommand = () => {
    // As the WebView does: the text is inserted at the selection, and the field told.
    const command = (name: string, ui: boolean, value: string) => {
      commands.push([name, ui, value])
      const el = document.activeElement
      if (name !== 'insertText' || !(el instanceof HTMLTextAreaElement)) {
        return false
      }
      el.setRangeText(value, el.selectionStart, el.selectionEnd, 'end')
      fireEvent.input(el, { target: { value: el.value } })
      return true
    }
    Object.defineProperty(document, 'execCommand', { value: command, configurable: true })
  }
  const pressTab = () => {
    leftToPage = fireEvent.keyDown(field(), { key: 'Tab' })
  }
  const noSuggestion = () => {
    expect(screen.queryByText('What about the train to Porto?')).toBeNull()
    expect(liveRegion()?.textContent).toBe('')
  }
  const fieldReads = (_ctx: unknown, text: string) => {
    expect(field()).toHaveValue(text)
  }
  const hears = (_ctx: unknown, text: string) => {
    expect(liveRegion()?.textContent).toBe(text)
  }

  Scenario('a suggestion shows in the empty composer after the turn', ({ Given, When, Then, And }) => {
    Given('an open conversation whose turn just ended', () => open())
    When('the suggestion {string} arrives', arrives)
    Then(
      'the composer shows {string} in grey with the hint {string}, hidden from screen readers',
      (_ctx, text: string, hint: string) => {
        const ghost = screen.getByText(text, { exact: false, ignore: 'script, style, [aria-live]' })
        expect(ghost).toHaveClass('text-muted-foreground')
        expect(ghost).toHaveAttribute('aria-hidden')
        expect(ghost.querySelector('kbd')).toHaveTextContent(hint)
        expect(field()).toHaveValue('')
        expect(field()).not.toHaveAttribute('placeholder')
      },
    )
    And('the screen reader hears {string}', hears)
  })

  Scenario('Tab types the suggestion in without sending it, and Enter sends it', ({ Given, When, Then, And }) => {
    Given('an open conversation whose turn just ended, in a WebView with the editing command', async () => {
      withEditingCommand()
      await open()
    })
    And('the suggestion {string} arrived', arrives)
    When('the user presses Tab in the composer', () => {
      field().focus()
      pressTab()
    })
    Then('{string} is typed in through the editing command', (_ctx, text: string) => {
      expect(commands).toEqual([['insertText', false, text]])
      expect(leftToPage).toBe(false)
    })
    And('the message field reads {string}', fieldReads)
    And('nothing was sent', () => {
      expect(backend.sent).toEqual([])
    })
    When('the user presses Enter', async () => {
      await user.type(field(), '{Enter}')
    })
    Then('the message {string} is sent', async (_ctx, text: string) => {
      await waitFor(() => {
        expect(backend.sent).toEqual([text])
      })
    })
  })

  Scenario('the first character typed hides the suggestion for good', ({ Given, When, Then, And }) => {
    Given('an open conversation whose turn just ended', () => open())
    And('the suggestion {string} arrived', arrives)
    When('the user types {string} then erases it', async (_ctx, text: string) => {
      await user.type(field(), `${text}{Backspace}`)
      expect(field()).toHaveValue('')
    })
    Then('the composer shows no suggestion', noSuggestion)
  })

  Scenario('Tab without a suggestion keeps its usual behaviour', ({ Given, When, Then }) => {
    Given('an open conversation whose turn just ended', () => open())
    When('the user presses Tab in the composer', pressTab)
    Then('the key was left to the page', () => {
      expect(leftToPage).toBe(true)
    })
  })

  Scenario('while the skill menu is open, Tab picks the skill', ({ Given, When, Then, And }) => {
    Given('an open conversation with the enabled skill {string}, whose turn just ended', async (_ctx, name: string) => {
      await open('en', [{ name, description: `About ${name}` }])
    })
    And('the suggestion {string} arrived', arrives)
    When('the user types {string} and presses Tab', async (_ctx, text: string) => {
      await user.type(field(), text)
      await user.keyboard('{Tab}')
    })
    Then('the composer shows the chip {string}', (_ctx, chip: string) => {
      expect(screen.getByText(chip)).toBeVisible()
    })
    And('the message field reads {string}', fieldReads)
  })

  Scenario('a suggestion that comes too late is ignored', ({ Given, When, Then }) => {
    Given('an open conversation whose turn just ended', () => open())
    When('the suggestion {string} arrives {int} seconds later', (_ctx, text: string, seconds: number) => {
      vi.setSystemTime(Date.now() + seconds * 1000)
      arrives(_ctx, text)
    })
    Then('the composer shows no suggestion', noSuggestion)
  })

  Scenario('the suggestion stays with its conversation', ({ Given, When, Then, And }) => {
    Given('an open conversation whose turn just ended', () => open())
    And('the suggestion {string} arrived', arrives)
    When('the user opens another conversation', async () => {
      rerender(view('c2'))
      await waitFor(() => {
        expect(backend.service.Open).toHaveBeenCalledWith('c2')
      })
    })
    Then('the composer shows no suggestion', noSuggestion)
  })

  Scenario('the screen reader hears the suggestion in French', ({ Given, When, Then }) => {
    Given('an open conversation in French whose turn just ended', () => open('fr'))
    When('the suggestion {string} arrives', arrives)
    Then('the screen reader hears {string}', hears)
  })
})
