import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ErrorLinksProvider, type ErrorLinks } from '@/shared/errors'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state = {
    // The model the conversation would use; null: no model is configured.
    model: null as { provider: string; model: string } | null,
    // The providers of the settings, with their last connection test.
    providers: [] as unknown[],
  }
  // Each step is a test and mock calls are cleared between tests: the
  // messages sent are recorded here.
  const sent: string[] = []
  return {
    listeners,
    state,
    sent,
    emit(name: string, data: object) {
      listeners.get(name)?.forEach((listener) => {
        listener({ data: { conversation: 'c1', ...data } })
      })
    },
    chat: {
      Open: vi.fn(() =>
        Promise.resolve({ id: 'c1', title: '', tainted: false, running: false, messages: [], currency: 'EUR' }),
      ),
      Send: vi.fn((_conversation: string, text: string) => {
        sent.push(text)
        return Promise.resolve()
      }),
      Cancel: vi.fn(() => Promise.resolve(true)),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve(
          state.model === null
            ? null
            : { ...state.model, local: false, capabilities: { reads: [], maxImageBytes: 0, maxImages: 0 } },
        ),
      ),
    },
    settings: {
      Get: vi.fn(() => Promise.resolve({ providers: state.providers })),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
// The connection tests are the settings' business: the conversation never
// decides from them that no model is configured.
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      const set = backend.listeners.get(name) ?? new Set()
      set.add(listener)
      backend.listeners.set(name, set)
      return () => set.delete(listener)
    },
  },
}))

const feature = await loadFeature('./no-model.feature')

/** The params of a failure, written "key=value, key=value". */
function paramsOf(written: string): Record<string, string> {
  return Object.fromEntries(
    written
      .split(',')
      .map((pair) => pair.trim())
      .filter((pair) => pair !== '')
      .map((pair) => {
        const [key = '', value = ''] = pair.split('=')
        return [key, value]
      }),
  )
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let user: UserEvent
  // The links the app gives the error messages; undefined: none.
  let links: ErrorLinks | undefined
  // The settings sections opened through a link.
  const openedSettings: string[] = []
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.model = null
    backend.state.providers = []
    backend.sent.length = 0
    backend.models.Selection.mockClear()
    links = undefined
    openedSettings.length = 0
    user = userEvent.setup()
  })

  const noModel = () => {
    backend.state.model = null
  }
  const appOpensSettings = () => {
    links = {
      openSettings: (section) => {
        openedSettings.push(section)
      },
    }
  }
  const open = async (_ctx: unknown, locale: string) => {
    if (!isLocale(locale)) {
      throw new Error(`unknown locale ${locale}`)
    }
    const view = (
      <ChatView
        conversationId="c1"
        createConversation={() => Promise.resolve('c1')}
        onConversationCreated={vi.fn()}
        onShowSources={vi.fn()}
      />
    )
    renderInLocale(links === undefined ? view : <ErrorLinksProvider value={links}>{view}</ErrorLinksProvider>, locale)
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith('c1')
    })
    // The answer of Selection has reached the composer.
    await act(() => Promise.resolve())
  }
  const type = async (_ctx: unknown, text: string) => {
    await user.type(screen.getByRole('textbox'), text)
  }
  const sendButton = (name: string) => screen.getByRole('button', { name })
  const thread = () => within(screen.getByRole('region', { name: 'Conversation' }))

  ScenarioOutline(
    'with no model configured, Send is disabled and the composer links to the provider settings',
    ({ Given, And, When, Then }, variables) => {
      Given('no model is configured', noModel)
      And('the app can open the settings', appOpensSettings)
      And('an open conversation in "<locale>"', (ctx: unknown) => open(ctx, String(variables['locale'])))
      When('I type "<text>"', (ctx: unknown) => type(ctx, String(variables['text'])))
      Then('"<send>" is disabled', async () => {
        await waitFor(() => {
          expect(sendButton(String(variables['send']))).toBeDisabled()
        })
      })
      And('"<send>" is explained by "<hint>"', () => {
        const describedBy = sendButton(String(variables['send'])).getAttribute('aria-describedby') ?? ''
        const explanation = describedBy === '' ? null : document.getElementById(describedBy)
        expect(explanation?.textContent ?? '').toContain(String(variables['hint']))
      })
      And('the composer offers "<link>"', () => {
        expect(screen.getByRole('button', { name: String(variables['link']) })).toBeVisible()
      })
    },
  )

  Scenario('with no model configured, Enter sends nothing', ({ Given, And, When, Then }) => {
    Given('no model is configured', noModel)
    And('an open conversation in {string}', open)
    And('I type {string}', type)
    When('I press Enter', async () => {
      await user.keyboard('{Enter}')
    })
    Then('nothing is sent', async () => {
      // Let a send that slipped through reach the backend.
      await act(() => Promise.resolve())
      expect(backend.sent).toEqual([])
    })
  })

  Scenario("the composer's link opens the provider settings", ({ Given, And, When, Then }) => {
    Given('no model is configured', noModel)
    And('the app can open the settings', appOpensSettings)
    And('an open conversation in {string}', open)
    When('I follow {string}', async (_ctx, name: string) => {
      await user.click(await screen.findByRole('button', { name }))
    })
    Then('the settings open at {string}', (_ctx, section: string) => {
      expect(openedSettings).toEqual([section])
    })
  })

  Scenario(
    'a provider whose connection test failed still lets the user send, and the conversation reports its error',
    ({ Given, And, When, Then }) => {
      Given(
        "the conversation's model is {string}, whose provider failed its last connection test",
        (_ctx, model: string) => {
          const [provider = '', name = ''] = model.split('/')
          backend.state.model = { provider, model: name }
          backend.state.providers = [
            {
              id: provider,
              kind: provider,
              local: false,
              models: [name],
              configured: true,
              keyRequired: true,
              keyMasked: 'sk-ant-••••7f3a',
              lastTest: {
                ok: false,
                testedAt: '2026-12-03T09:00:00Z',
                models: null,
                error: { code: 'model.unauthorized', params: { provider } },
              },
            },
          ]
        },
      )
      And('an open conversation in {string}', open)
      When('I send {string}', async (_ctx, text: string) => {
        await type(_ctx, text)
        await user.click(sendButton('Send'))
        await waitFor(() => {
          expect(backend.sent).toEqual([text])
        })
      })
      And(
        'the agent stops with the error code {string} and the params {string}',
        (_ctx, code: string, params: string) => {
          act(() => {
            backend.emit('agent:event', { kind: 'finished', error: { code, params: paramsOf(params) } })
          })
        },
      )
      Then('the message {string} is shown in the conversation', async (_ctx, text: string) => {
        await waitFor(() => {
          expect(thread().getByText(text)).toBeVisible()
        })
      })
      And('the composer does not say {string}', (_ctx, text: string) => {
        expect(screen.queryByText(text)).toBeNull()
      })
    },
  )
})
