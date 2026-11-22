import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, fireEvent, render, screen, waitFor, type RenderResult } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { errorKey, errorMessage } from '@/shared/errors'
import { untyped } from '@/shared/errors/appError'
import { createI18n, isLocale, type Locale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

/** What the recorder hands back once stopped (E17-14, `api/recorder`). */
interface Recorded {
  data: Uint8Array
  mimeType: string
}

/** How the transcription of the dictation answers. */
type Answer = { kind: 'text'; text: string } | { kind: 'pending' } | { kind: 'fail'; code: string; params: Record<string, string> }

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state: {
    missing: unknown
    answer: Answer
    startError: string | undefined
    maxAudioSeconds: number
    recorded: Recorded
  } = {
    missing: null,
    answer: { kind: 'text', text: '' },
    startError: undefined,
    maxAudioSeconds: 3600,
    // The start of a WebM file, as MediaRecorder writes it, then some sound.
    recorded: { data: new Uint8Array([0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x86, 0x81, 0x01, 7, 7, 7]), mimeType: 'audio/webm;codecs=opus' },
  }
  // Each step is a test and mock calls are cleared between tests: the calls
  // are recorded here, in order.
  const calls = {
    order: [] as string[],
    transcribed: [] as string[],
    transcriptionsCancelled: 0,
    stopped: 0,
    recordingsCancelled: 0,
    sent: 0,
    agentCancelled: [] as string[],
    downloads: 0,
  }
  return {
    listeners,
    state,
    calls,
    emit(name: string, data?: unknown) {
      listeners.get(name)?.forEach((l) => {
        l({ data })
      })
    },
    chat: {
      Open: vi.fn((id: string) => Promise.resolve({ id, title: '', tainted: false, running: false, messages: [], currency: 'EUR' })),
      Send: vi.fn(() => {
        calls.sent++
        return Promise.resolve()
      }),
      Cancel: vi.fn((id: string) => {
        calls.agentCancelled.push(id)
        return Promise.resolve(true)
      }),
      AttachmentLimits: vi.fn(() =>
        Promise.resolve({ pasteTextChars: 5000, maxFileBytes: 32 << 20, maxMessageBytes: 64 << 20, maxAudioSeconds: state.maxAudioSeconds }),
      ),
    },
    speech: {
      Missing: vi.fn(() => {
        calls.order.push('model checked')
        return Promise.resolve(state.missing)
      }),
      Download: vi.fn(() => {
        calls.downloads++
        return Promise.resolve()
      }),
      CancelDownload: vi.fn(() => Promise.resolve(true)),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve({ provider: 'p', model: 'm', local: false, capabilities: { reads: [], maxImageBytes: 0, maxImages: 0 } }),
      ),
    },
    // The recorder of the webview (getUserMedia + MediaRecorder), a double.
    recorder: {
      startRecording: vi.fn(() => {
        calls.order.push('microphone opened')
        if (state.startError !== undefined) {
          return Promise.reject(new DOMException('the microphone cannot be used', state.startError))
        }
        return Promise.resolve({
          stop: () => {
            calls.stopped++
            return Promise.resolve(state.recorded)
          },
          cancel: () => {
            calls.recordingsCancelled++
          },
        })
      }),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/speechmodelservice', () => backend.speech)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
// The binding of DictationService (E17-14): Transcribe(data) answers the
// plain text; cancelling its promise cancels the transcription.
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/dictationservice', async () => {
  const { CancellablePromise } = await vi.importActual<typeof import('@wailsio/runtime')>('@wailsio/runtime')
  return {
    Transcribe: (data: string | null) => {
      backend.calls.transcribed.push(data ?? '')
      const answer = backend.state.answer
      return new CancellablePromise<string>(
        (resolve, reject) => {
          if (answer.kind === 'text') {
            resolve(answer.text)
          } else if (answer.kind === 'fail') {
            reject(new Error('refused', { cause: { code: answer.code, params: answer.params } }))
          }
        },
        () => {
          backend.calls.transcriptionsCancelled++
        },
      )
    },
  }
})
vi.mock('./api/recorder', () => backend.recorder)
vi.mock('@wailsio/runtime', async (importOriginal) => {
  const runtime = await importOriginal<typeof import('@wailsio/runtime')>()
  return {
    ...runtime,
    // Any other binding never settles, as in test/setup.ts.
    Call: { ...runtime.Call, ByID: () => new runtime.CancellablePromise(() => undefined) },
    Events: {
    On: (name: string, listener: (event: { data: unknown }) => void) => {
      const set = backend.listeners.get(name) ?? new Set()
      set.add(listener)
      backend.listeners.set(name, set)
        return () => set.delete(listener)
      },
    },
  }
})

const feature = await loadFeature('./dictation.feature')

/** The fixed time of the feature: the clock starts here. */
const REFERENCE = new Date(2026, 10, 22, 9, 0)

const AGENT = 'agent:event'
const SPEECH_MODEL = 'speech:model'
const SOURCE = 'https://huggingface.co/ggerganov/whisper.cpp/ggml-small.bin'

/** The operating system the webview reports, as Wails and the browser tell it. */
const SYSTEMS: Record<string, { os: string; userAgent: string }> = {
  macOS: { os: 'darwin', userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 15_1) AppleWebKit/605.1.15 (KHTML, like Gecko)' },
  Windows: { os: 'windows', userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Edg/131.0' },
}

function base64(bytes: Uint8Array): string {
  return btoa(Array.from(bytes, (b) => String.fromCharCode(b)).join(''))
}

function escaped(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario, AfterEachScenario }) => {
  let user: UserEvent
  // Whether the fake clock runs: Testing Library's waitFor then never fires.
  let clock = false
  let rendered: RenderResult | undefined
  let locale: Locale | undefined
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.missing = null
    backend.state.answer = { kind: 'text', text: '' }
    backend.state.startError = undefined
    backend.state.maxAudioSeconds = 3600
    backend.calls.order.length = 0
    backend.calls.transcribed.length = 0
    backend.calls.transcriptionsCancelled = 0
    backend.calls.stopped = 0
    backend.calls.recordingsCancelled = 0
    backend.calls.sent = 0
    backend.calls.agentCancelled.length = 0
    backend.calls.downloads = 0
    clock = false
    rendered = undefined
    locale = undefined
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.useRealTimers()
    Reflect.deleteProperty(navigator, 'userAgent')
    const wails = (window as { _wails?: Record<string, unknown> })._wails
    if (wails !== undefined) {
      Reflect.deleteProperty(wails, 'environment')
    }
    Reflect.deleteProperty(document, 'execCommand')
  })

  /** From now on, time only passes when a step says so. */
  const startClock = () => {
    vi.useFakeTimers({
      now: REFERENCE,
      toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date', 'performance', 'requestAnimationFrame', 'cancelAnimationFrame'],
    })
    clock = true
  }
  // user-event waits on a timer of its own, which the fake clock holds:
  // under the clock, a click is the DOM event, then the promises settle.
  const press = async (target: HTMLElement) => {
    if (!clock) {
      await user.click(target)
      return
    }
    act(() => {
      fireEvent.click(target)
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0)
    })
  }
  /** Lets the pending promises settle, then checks. */
  const eventually = async (check: () => void) => {
    if (clock) {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0)
      })
      check()
      return
    }
    await waitFor(check)
  }
  const pass = async (ms: number) => {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(ms)
    })
  }

  const view = (conversationId: string) => (
    <ChatView conversationId={conversationId} createConversation={() => Promise.resolve('c9')} onConversationCreated={vi.fn()} onShowSources={vi.fn()} />
  )
  const open = async (lng?: Locale) => {
    locale = lng
    rendered = lng === undefined ? render(view('c1')) : renderInLocale(view('c1'), lng)
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith('c1')
    })
  }
  const opens = () => open()
  const opensIn = (_ctx: unknown, lng: string) => {
    if (!isLocale(lng)) {
      throw new Error(`unknown locale ${lng}`)
    }
    return open(lng)
  }
  const opensOn = async (_ctx: unknown, system: string) => {
    const found = SYSTEMS[system]
    if (found === undefined) {
      throw new Error(`unknown system ${system}`)
    }
    const w = window as { _wails?: Record<string, unknown> }
    w._wails = Object.assign(w._wails ?? {}, { environment: { OS: found.os, Arch: 'arm64', Debug: false } })
    Object.defineProperty(navigator, 'userAgent', { value: found.userAgent, configurable: true })
    await open()
  }
  const opensWithoutModel = async (_ctx: unknown, modelSize: string, size: number) => {
    backend.state.missing = { modelSize, size, source: SOURCE }
    await open()
  }

  const field = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: /^(Message to the assistant|Message à l'assistant)$/ })
  const button = (name: string) => screen.getByRole('button', { name })
  const typedWithCursorAfter = async (_ctx: unknown, text: string, before: string) => {
    await user.type(field(), text)
    field().setSelectionRange(before.length, before.length)
  }
  const choose = async (_ctx: unknown, name: string) => {
    await press(button(name))
  }
  /** Chooses Dictate, and waits for the recording to show its Stop. */
  const dictating = async (_ctx: unknown, said: string) => {
    backend.state.answer = { kind: 'text', text: said }
    await press(button(locale === 'fr' ? 'Dicter' : 'Dictate'))
    await eventually(() => {
      expect(button(locale === 'fr' ? 'Arrêter la dictée' : 'Stop dictation')).toBeEnabled()
    })
  }
  const stopStillTranscribing = async () => {
    await dictating(undefined, '')
    backend.state.answer = { kind: 'pending' }
    await press(button('Stop dictation'))
    await eventually(() => {
      expect(backend.calls.transcribed).toHaveLength(1)
    })
  }
  const agentAnswering = async (_ctx: unknown, text: string) => {
    await user.type(field(), `${text}{Enter}`)
    await waitFor(() => {
      expect(backend.chat.Send).toHaveBeenCalledWith('c1', text, '', [])
    })
    act(() => {
      backend.emit(AGENT, { conversation: 'c1', kind: 'text', text: 'Working on it' })
    })
    await waitFor(() => {
      expect(button('Stop')).toBeEnabled()
    })
  }
  const openAgentAnswering = async (_ctx: unknown, text: string) => {
    await open()
    await agentAnswering(undefined, text)
  }
  const pressEsc = async () => {
    await user.keyboard('{Escape}')
  }
  const downloadChosen = async () => {
    await user.click(button('Dictate'))
    await user.click(await screen.findByRole('button', { name: /^Download the speech model \(466 MB\)/ }))
  }

  const shows = async (_ctx: unknown, text: string) => {
    await eventually(() => {
      expect(screen.getAllByText(new RegExp(escaped(text))).length).toBeGreaterThan(0)
    })
  }
  const alerts = async (_ctx: unknown, text: string) => {
    await eventually(() => {
      const found = screen.getAllByRole('alert').map((a) => a.textContent)
      expect(found.some((t) => t.includes(text))).toBe(true)
    })
  }
  const offersShowing = (_ctx: unknown, name: string, label: string) => {
    const found = button(name)
    expect(found).toBeEnabled()
    expect(found).toHaveTextContent(label)
  }
  const reads = async (_ctx: unknown, text: string) => {
    await eventually(() => {
      expect(field()).toHaveValue(text)
    })
  }
  const readsWithCursorAfter = async (_ctx: unknown, text: string, after: string) => {
    await reads(undefined, text)
    expect(field()).toHaveFocus()
    expect(field().selectionStart).toBe(text.indexOf(after) + after.length)
    expect(field().selectionEnd).toBe(text.indexOf(after) + after.length)
  }
  const transcribedOnce = async () => {
    await eventually(() => {
      expect(backend.calls.stopped).toBe(1)
      expect(backend.calls.transcribed).toEqual([base64(backend.state.recorded.data)])
    })
  }
  const nothingTranscribed = () => {
    expect(backend.calls.transcribed).toEqual([])
  }
  const cancelledNothingTranscribed = async () => {
    await eventually(() => {
      expect(backend.calls.recordingsCancelled).toBe(1)
    })
    expect(backend.calls.stopped).toBe(0)
    nothingTranscribed()
  }
  const microphoneNotOpened = () => {
    expect(backend.calls.order).not.toContain('microphone opened')
  }
  const dictateIs = async (state: string) => {
    await eventually(() => {
      const dictate = button('Dictate')
      if (state === 'enabled') {
        expect(dictate).toBeEnabled()
      } else {
        expect(dictate).toBeDisabled()
      }
    })
  }

  Scenario('Dictate records, showing the elapsed time and a Stop of its own', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    When('I dictate for {int} seconds', async (_ctx, seconds: number) => {
      startClock()
      await press(button('Dictate'))
      await pass(seconds * 1000)
    })
    Then('the speech model was checked before the microphone was opened', () => {
      const order = backend.calls.order
      expect(order.filter((c) => c === 'microphone opened')).toHaveLength(1)
      expect(order.slice(0, order.indexOf('microphone opened'))).toContain('model checked')
    })
    And('the composer shows {string}', shows)
    And('the composer offers {string}, showing {string}', offersShowing)
    And('nothing is transcribed yet', nothingTranscribed)
  })

  Scenario('Stop types the transcript in at the cursor and sends nothing', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I typed {string} with the cursor after {string}', typedWithCursorAfter)
    And('I am dictating {string}', dictating)
    When('I choose {string}', choose)
    Then('the recording was stopped and transcribed once, from its bytes', transcribedOnce)
    And('the message field reads {string}, with the cursor after {string}', readsWithCursorAfter)
    And('nothing is sent', () => {
      expect(backend.calls.sent).toBe(0)
    })
  })

  ScenarioOutline(
    'the dictated text goes over the selection, after a space only when needed',
    ({ Given, When, Then, And }, variables) => {
      Given('an open conversation', opens)
      And('I typed "<typed>" and selected from <from> to <to>', async () => {
        const typed = String(variables['typed'] ?? '')
        if (typed !== '') {
          await user.type(field(), typed)
        }
        field().setSelectionRange(Number(variables['from']), Number(variables['to']))
      })
      And('I am dictating "<said>"', () => dictating(undefined, String(variables['said'])))
      When('I choose "Stop dictation"', () => choose(undefined, 'Stop dictation'))
      Then('the message field reads "<reads>"', () => reads(undefined, String(variables['reads'])))
    },
  )

  Scenario('Esc while recording cancels the dictation, not the agent', ({ Given, When, Then, And }) => {
    Given('an open conversation where the agent is answering {string}', openAgentAnswering)
    And('I am dictating {string}', dictating)
    When('I press Esc', pressEsc)
    Then('the recording is cancelled and nothing is transcribed', cancelledNothingTranscribed)
    And('the agent is still answering', () => {
      expect(backend.calls.agentCancelled).toEqual([])
      expect(button('Stop')).toBeEnabled()
    })
  })

  Scenario('a second Esc stops the agent', ({ Given, When, Then, And }) => {
    Given('an open conversation where the agent is answering {string}', openAgentAnswering)
    And('I am dictating {string}', dictating)
    And('I pressed Esc', async () => {
      await pressEsc()
      await waitFor(() => {
        expect(screen.queryByRole('button', { name: 'Stop dictation' })).toBeNull()
      })
      expect(backend.calls.agentCancelled).toEqual([])
    })
    When('I press Esc', pressEsc)
    Then('the agent is cancelled at once', () => {
      expect(backend.calls.agentCancelled).toEqual(['c1'])
    })
  })

  Scenario('Esc during the transcription cancels it, and nothing is typed in', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I typed {string} with the cursor after {string}', typedWithCursorAfter)
    And('I stopped a dictation that is still being transcribed', stopStillTranscribing)
    When('I press Esc', pressEsc)
    Then('the transcription is cancelled', async () => {
      await waitFor(() => {
        expect(backend.calls.transcriptionsCancelled).toBe(1)
      })
    })
    And('the message field reads {string}', reads)
  })

  ScenarioOutline('a microphone that cannot be used is explained (<error> on <os>)', ({ Given, When, Then, And }, variables) => {
    Given('an open conversation, on <os>', () => opensOn(undefined, String(variables['os'])))
    And('the microphone fails with "<error>"', () => {
      backend.state.startError = String(variables['error'])
    })
    When('I choose "Dictate"', () => choose(undefined, 'Dictate'))
    Then('the composer alerts "<explanation>"', () => alerts(undefined, String(variables['explanation'])))
    And('nothing is transcribed yet', nothingTranscribed)
  })

  Scenario('without the speech model, Dictate offers its download and records nothing', ({ Given, When, Then, And }) => {
    Given('an open conversation, without the speech model {string} of {int} bytes', opensWithoutModel)
    When('I choose {string}', choose)
    Then('the composer offers {string}', async (_ctx, label: string) => {
      expect(await screen.findByRole('button', { name: new RegExp(`^${escaped(label)}`) })).toBeEnabled()
    })
    And('the microphone was not opened', microphoneNotOpened)
  })

  Scenario('once the speech model is downloaded, the dictation waits for the user', ({ Given, When, Then, And }) => {
    Given('an open conversation, without the speech model {string} of {int} bytes', opensWithoutModel)
    And('I chose {string}, then {string}', downloadChosen)
    When('the speech model download is done', () => {
      act(() => {
        backend.emit(SPEECH_MODEL, { state: 'running', percent: 100 })
        backend.emit(SPEECH_MODEL, { state: 'done', percent: 100 })
      })
    })
    Then('the speech model was downloaded once', () => {
      expect(backend.calls.downloads).toBe(1)
    })
    And('the microphone was not opened', microphoneNotOpened)
    And('{string} is enabled', () => dictateIs('enabled'))
  })

  ScenarioOutline('Dictate is <state> while <situation>', ({ Given, When, Then }, variables) => {
    Given('an open conversation', opens)
    When('<situation>', async () => {
      switch (variables['situation']) {
        case 'a dictation is being transcribed':
          await stopStillTranscribing()
          return
        case 'the speech model is being downloaded':
          backend.state.missing = { modelSize: 'small', size: 488636416, source: SOURCE }
          await downloadChosen()
          act(() => {
            backend.emit(SPEECH_MODEL, { state: 'running', percent: 25 })
          })
          return
        default:
          await agentAnswering(undefined, 'Long task')
      }
    })
    Then('"Dictate" is <state>', () => dictateIs(String(variables['state'])))
  })

  Scenario('a dictation in which nothing was said types nothing in', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I typed {string} with the cursor after {string}', typedWithCursorAfter)
    And('I am dictating {string}', dictating)
    When('I choose {string}', choose)
    Then('the composer shows {string}', shows)
    And('the message field reads {string}', reads)
  })

  Scenario('at the duration limit, the recording stops by itself and is transcribed', ({ Given, When, Then, And }) => {
    Given('an open conversation, where audio lasts at most {int} minutes', async (_ctx, minutes: number) => {
      backend.state.maxAudioSeconds = minutes * 60
      await open()
      startClock()
    })
    And('I am dictating {string}', dictating)
    When('{int} minutes pass', async (_ctx, minutes: number) => {
      await pass(minutes * 60 * 1000)
    })
    Then('the recording was stopped and transcribed once, from its bytes', transcribedOnce)
    And('the message field reads {string}', reads)
    And('the composer shows {string}', shows)
  })

  ScenarioOutline('a dictation that fails shows the message of its code (<code>, <locale>)', ({ Given, When, Then, And }, variables) => {
    const code = () => String(variables['code'])
    const params = (): Record<string, string> => (code() === 'dictation.too_long' ? { limit: '60' } : {})
    Given('an open conversation, in "<locale>"', () => opensIn(undefined, String(variables['locale'])))
    And('I am dictating "meet at noon"', () => dictating(undefined, 'meet at noon'))
    When('the transcription of the dictation fails with "<code>"', async () => {
      backend.state.answer = { kind: 'fail', code: code(), params: params() }
      await choose(undefined, locale === 'fr' ? 'Arrêter la dictée' : 'Stop dictation')
    })
    Then('the composer alerts the "<locale>" message of "<code>"', async () => {
      const lng = String(variables['locale'])
      if (!isLocale(lng)) {
        throw new Error(`unknown locale ${lng}`)
      }
      const i18n = createI18n(lng)
      // The code has its own message, in this locale: never the fallback.
      expect(i18n.exists(errorKey(code()))).toBe(true)
      const message = errorMessage(
        { t: (key, values) => untyped(i18n.t)(key, values), exists: (key) => i18n.exists(key), locale: lng },
        { code: code(), params: params() },
      )
      await alerts(undefined, message)
    })
  })

  Scenario('switching to another conversation cancels the dictation', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I am dictating {string}', dictating)
    When('I open another conversation', async () => {
      rendered?.rerender(view('c2'))
      await waitFor(() => {
        expect(backend.chat.Open).toHaveBeenCalledWith('c2')
      })
    })
    Then('the recording is cancelled and nothing is transcribed', cancelledNothingTranscribed)
  })

  Scenario('the dictation is translated', ({ Given, When, Then }) => {
    Given('an open conversation, in {string}', opensIn)
    When('I choose {string}', async (_ctx, name: string) => {
      await choose(undefined, name)
    })
    Then('the composer offers {string}, showing {string}', async (_ctx, name: string, label: string) => {
      await screen.findByRole('button', { name })
      offersShowing(undefined, name, label)
    })
  })
})

