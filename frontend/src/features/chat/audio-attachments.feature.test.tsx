import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { errorKey, errorMessage } from '@/shared/errors'
import { untyped } from '@/shared/errors/appError'
import { createI18n, isLocale, type Locale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { ChatView } from './components/ChatView'

interface Info {
  id: string
  name: string
  mediaType: string
  size: number
  kind: string
  available?: boolean
  durationSeconds?: number
}

const backend = vi.hoisted(() => {
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>()
  const state: { next: unknown[]; messages: unknown[]; missing: unknown } = { next: [], messages: [], missing: null }
  // Each step is a test and mock calls are cleared between tests: the calls
  // are recorded here.
  const calls = {
    transcribed: [] as string[],
    cancelled: [] as string[],
    transcripts: [] as string[],
    downloads: 0,
    downloadsCancelled: 0,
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
      Open: vi.fn(() =>
        Promise.resolve({ id: 'c1', title: '', tainted: false, running: false, messages: state.messages, currency: 'EUR' }),
      ),
      Send: vi.fn(() => Promise.resolve()),
      Cancel: vi.fn(() => Promise.resolve(true)),
      PickFiles: vi.fn(() => Promise.resolve(state.next)),
      RemoveAttachment: vi.fn(() => Promise.resolve()),
      OpenAttachment: vi.fn(() => Promise.resolve()),
      SaveAttachment: vi.fn(() => Promise.resolve()),
      // E17-13: the transcription of a registered audio or video, and its
      // stored transcript.
      Transcribe: vi.fn((conversation: string, id: string) => {
        calls.transcribed.push(`${conversation}/${id}`)
        return Promise.resolve()
      }),
      CancelTranscription: vi.fn((id: string) => {
        calls.cancelled.push(id)
        return Promise.resolve(true)
      }),
      AttachmentTranscript: vi.fn((conversation: string, id: string) => {
        calls.transcripts.push(`${conversation}/${id}`)
        return Promise.resolve({
          durationSeconds: 185,
          segments: [
            { start: 0, end: 2.5, text: 'Hello everyone' },
            { start: 2.5, end: 6, text: 'Let us begin' },
          ],
        })
      }),
    },
    // E17-13: the speech model, offered for download on the chip.
    speech: {
      Missing: vi.fn(() => Promise.resolve(state.missing)),
      Download: vi.fn(() => {
        calls.downloads++
        return Promise.resolve()
      }),
      CancelDownload: vi.fn(() => {
        calls.downloadsCancelled++
        return Promise.resolve(true)
      }),
    },
    models: {
      Selection: vi.fn(() =>
        Promise.resolve({ provider: 'p', model: 'm', local: false, capabilities: { reads: [], maxImageBytes: 0, maxImages: 0 } }),
      ),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/chatservice', () => backend.chat)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/speechmodelservice', () => backend.speech)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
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

const feature = await loadFeature('./audio-attachments.feature')

/** The events of the backend the interface listens to (E17-13). */
const TRANSCRIPTION = 'attachments:transcription'
const SPEECH_MODEL = 'speech:model'

const SOURCE = 'https://huggingface.co/ggerganov/whisper.cpp/ggml-small.bin'

const MEDIA: Record<string, [string, string]> = {
  mp3: ['audio', 'audio/mpeg'],
  m4a: ['audio', 'audio/mp4'],
  mp4: ['video', 'video/mp4'],
}

function media(name: string, extra: Partial<Info> = {}): Info {
  const [kind, mediaType] = MEDIA[name.split('.').pop() ?? ''] ?? ['audio', 'audio/mpeg']
  return { id: `id-${name}`, name, mediaType, size: 1_200_000, kind, ...extra }
}

/** Starts the label of an accessible name: the visible label, then anything. */
function startingWith(label: string): RegExp {
  return new RegExp(`^${label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`)
}

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let user: UserEvent
  BeforeEachScenario(() => {
    backend.listeners.clear()
    backend.state.next = []
    backend.state.messages = []
    backend.state.missing = null
    backend.calls.transcribed.length = 0
    backend.calls.cancelled.length = 0
    backend.calls.transcripts.length = 0
    backend.calls.downloads = 0
    backend.calls.downloadsCancelled = 0
    user = userEvent.setup()
  })

  const view = () => (
    <ChatView conversationId="c1" createConversation={() => Promise.resolve('c9')} onConversationCreated={vi.fn()} onShowSources={vi.fn()} />
  )
  const open = async (locale?: Locale) => {
    if (locale === undefined) {
      render(view())
    } else {
      renderInLocale(view(), locale)
    }
    await waitFor(() => {
      expect(backend.models.Selection).toHaveBeenCalledWith('c1')
    })
  }
  const opens = () => open()
  const opensIn = (_ctx: unknown, locale: string) => {
    if (!isLocale(locale)) {
      throw new Error(`unknown locale ${locale}`)
    }
    return open(locale)
  }
  // A chip is found by the full name of its file, in the composer.
  const chip = (name: string) => {
    const list = screen.getByRole('list', { name: /^(Attachments|Pièces jointes)$/ })
    const item = within(list).getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no chip ${name}`)
    }
    return item
  }
  const attach = async (...infos: Info[]) => {
    backend.state.next = infos.map((info) => ({ name: info.name, attachment: info }))
    await user.click(screen.getByRole('button', { name: /^(Attach files|Joindre des fichiers)$/ }))
    for (const info of infos) {
      await screen.findByTitle(info.name)
    }
  }
  const attached = (_ctx: unknown, name: string) => attach(media(name))
  const progress = (name: string, data: Record<string, unknown>) => {
    act(() => {
      backend.emit(TRANSCRIPTION, { id: `id-${name}`, name, percent: 0, durationSeconds: 0, ...data })
    })
  }
  const failure = (name: string, code: string) => {
    const params: Record<string, string> = {
      'transcription.unavailable': {},
      'attachment.audio_unreadable': { name },
      'transcription.language_unsupported': { language: 'xx' },
      'attachment.too_long': { name, limit: '60' },
    }[code] ?? { name }
    progress(name, { state: 'failed', error: { code, params } })
  }
  const modelMissing = (name: string, modelSize: string, size: number) => {
    progress(name, {
      state: 'failed',
      error: { code: 'transcription.model_missing', params: { modelSize, size: String(size), source: SOURCE } },
    })
  }
  const send = () => screen.getByRole('button', { name: /^(Send|Envoyer)$/ })
  const shows = async (_ctx: unknown, name: string, text: string) => {
    await waitFor(() => {
      expect(chip(name)).toHaveTextContent(text)
    })
  }
  const offers = async (_ctx: unknown, name: string, label: string) => {
    expect(await within(chip(name)).findByRole('button', { name: startingWith(label) })).toBeEnabled()
  }
  const chooseOnChip = async (_ctx: unknown, label: string, name: string) => {
    await user.click(await within(chip(name)).findByRole('button', { name: startingWith(label) }))
  }
  const sendDisabled = () => {
    expect(send()).toBeDisabled()
  }
  const startedTimes = (name: string, times: number) => {
    expect(backend.calls.transcribed.filter((c) => c === `c1/id-${name}`)).toHaveLength(times)
  }
  const waitingForModel = async (_ctx: unknown, a: string, b: string, modelSize: string, size: number) => {
    await opens()
    await attach(media(a), media(b))
    modelMissing(a, modelSize, size)
    modelMissing(b, modelSize, size)
  }
  const choseDownload = async (_ctx: unknown, name: string) => {
    await chooseOnChip(undefined, 'Download the speech model', name)
  }
  const speechModel = (data: Record<string, unknown>) => {
    act(() => {
      backend.emit(SPEECH_MODEL, { percent: 0, ...data })
    })
  }

  // The thread: a reopened conversation, and the card of a sent file.
  const reopen = async (text: string, attachments: Info[], locale?: Locale) => {
    backend.state.messages = [
      { role: 'user', text, at: '2026-11-22T09:00:00Z', attachments },
      { role: 'assistant', text: 'Done.' },
    ]
    await open(locale)
    await screen.findByText(text)
  }
  const thread = () => screen.getByRole('region', { name: /^(Conversation)$/ })
  const card = (name: string) => {
    const item = within(thread()).getByTitle(name).closest('li')
    if (item === null) {
      throw new Error(`no card ${name}`)
    }
    return item
  }
  // A card's button by the text it shows.
  const cardButton = (name: string, label: string) => {
    const found = within(card(name)).getByText(label).closest('button')
    if (found === null) {
      throw new Error(`no ${label} on the card ${name}`)
    }
    return found
  }

  ScenarioOutline('an attached recording or video is transcribed on its chip, and Send waits for it (<file>)', ({ Given, When, Then, And }, variables) => {
    const file = () => String(variables['file'])
    Given('an open conversation', opens)
    And('I attached "<file>", <description>', () => attach(media(file())))
    When('the transcription of "<file>" reaches 40%', () => {
      progress(file(), { state: 'running', percent: 40 })
    })
    Then('the chip "<file>" shows "Transcribing… 40%"', () => shows(undefined, file(), 'Transcribing… 40%'))
    And('the transcription of "<file>" was started once, for this conversation', () => {
      expect(backend.calls.transcribed).toEqual([`c1/id-${file()}`])
    })
    And('"Send" is disabled', sendDisabled)
  })

  Scenario('a transcribed recording shows its duration on its chip, and can be sent', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I attached {string}, an MP3 file', attached)
    When('the transcription of {string} is done, lasting {int} seconds', (_ctx, name: string, seconds: number) => {
      progress(name, { state: 'done', percent: 100, durationSeconds: seconds })
    })
    Then('the chip {string} shows {string}', shows)
    And('{string} is enabled', async () => {
      await waitFor(() => {
        expect(send()).toBeEnabled()
      })
    })
  })

  Scenario('the transcription can be cancelled from its chip', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I attached {string}, an MP3 file, whose transcription reached {int}%', async (_ctx, name: string, percent: number) => {
      await attach(media(name))
      progress(name, { state: 'running', percent })
    })
    When('I choose {string} on the chip {string}', chooseOnChip)
    Then('the transcription of {string} is cancelled', (_ctx, name: string) => {
      expect(backend.calls.cancelled).toEqual([`id-${name}`])
    })
  })

  ScenarioOutline('a transcription that stopped offers Retry only when retrying can help (<outcome>)', ({ Given, When, Then, And }, variables) => {
    Given('an open conversation', opens)
    And('I attached {string}, an MP3 file', attached)
    When('the transcription of "memo.mp3" <outcome>', () => {
      const outcome = String(variables['outcome'])
      const code = /^fails with "(.+)"$/.exec(outcome)?.[1]
      if (code === undefined) {
        progress('memo.mp3', { state: 'cancelled' })
      } else {
        failure('memo.mp3', code)
      }
    })
    Then('the chip "memo.mp3" <offers> "Retry"', async () => {
      const item = chip('memo.mp3')
      if (variables['offers'] === 'offers') {
        expect(await within(item).findByRole('button', { name: startingWith('Retry') })).toBeEnabled()
      } else {
        // The chip has settled on its failure before Retry is looked for.
        await within(item).findByRole('alert')
        expect(within(item).queryByRole('button', { name: startingWith('Retry') })).toBeNull()
      }
    })
    And('the chip "memo.mp3" offers "Remove memo.mp3"', () => offers(undefined, 'memo.mp3', 'Remove memo.mp3'))
    And('"Send" is disabled', sendDisabled)
  })

  ScenarioOutline('a failed transcription shows the message of its code (<code>, <locale>)', ({ Given, When, Then, And }, variables) => {
    const locale = () => String(variables['locale'])
    const code = () => String(variables['code'])
    Given('an open conversation, in "<locale>"', () => opensIn(undefined, locale()))
    And('I attached {string}, an MP3 file', attached)
    When('the transcription of "memo.mp3" fails with "<code>"', () => {
      failure('memo.mp3', code())
    })
    Then('the chip "memo.mp3" alerts the "<locale>" message of "<code>"', async () => {
      const lng = locale()
      if (!isLocale(lng)) {
        throw new Error(`unknown locale ${lng}`)
      }
      const i18n = createI18n(lng)
      // The code has its own message, in this locale: never the fallback.
      expect(i18n.exists(errorKey(code()))).toBe(true)
      const params: Record<string, string> = {
        'transcription.unavailable': {},
        'attachment.audio_unreadable': { name: 'memo.mp3' },
        'transcription.language_unsupported': { language: 'xx' },
        'attachment.too_long': { name: 'memo.mp3', limit: '60' },
      }[code()] ?? {}
      const message = errorMessage(
        { t: (key, values) => untyped(i18n.t)(key, values), exists: (key) => i18n.exists(key), locale: lng },
        { code: code(), params },
      )
      expect(await within(chip('memo.mp3')).findByRole('alert')).toHaveTextContent(message)
    })
  })

  Scenario('Retry starts the transcription again', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I attached {string}, an MP3 file, whose transcription was cancelled', async (_ctx, name: string) => {
      await attach(media(name))
      progress(name, { state: 'cancelled' })
    })
    When('I choose {string} on the chip {string}', chooseOnChip)
    Then('the transcription of {string} was started twice', async (_ctx, name: string) => {
      await waitFor(() => {
        startedTimes(name, 2)
      })
    })
  })

  Scenario('without the speech model, the chip offers its download, with the size still to download', ({ Given, When, Then, And }) => {
    Given('an open conversation', opens)
    And('I attached {string}, an MP3 file', attached)
    When(
      'the transcription of {string} fails as the speech model {string} of {int} bytes is missing',
      (_ctx, name: string, modelSize: string, size: number) => {
        modelMissing(name, modelSize, size)
      },
    )
    Then('the chip {string} offers {string}', offers)
    And('the chip {string} offers {string}', offers)
    And('{string} is disabled', sendDisabled)
  })

  Scenario('one download of the speech model serves every waiting chip, with its progress', ({ Given, When, Then, And }) => {
    Given('an open conversation', () => undefined)
    And('I attached {string} and {string}, both waiting for the speech model {string} of {int} bytes', waitingForModel)
    When('I choose {string} on the chip {string}', chooseOnChip)
    And('the speech model download reaches {int}%', (_ctx, percent: number) => {
      speechModel({ state: 'running', percent })
    })
    Then('the speech model is downloaded once', () => {
      expect(backend.calls.downloads).toBe(1)
    })
    And('the chips {string} and {string} show {string}', async (_ctx, a: string, b: string, text: string) => {
      await shows(undefined, a, text)
      await shows(undefined, b, text)
    })
    And('the chip {string} offers {string}', offers)
  })

  Scenario('once the speech model is downloaded, the waiting transcriptions start', ({ Given, When, Then, And }) => {
    Given('an open conversation', () => undefined)
    And('I attached {string} and {string}, both waiting for the speech model {string} of {int} bytes', waitingForModel)
    And('I chose to download the speech model on the chip {string}', choseDownload)
    When('the speech model download is done', () => {
      speechModel({ state: 'done', percent: 100 })
    })
    Then('the transcriptions of {string} and {string} are started again', async (_ctx, a: string, b: string) => {
      await waitFor(() => {
        startedTimes(a, 2)
        startedTimes(b, 2)
      })
    })
  })

  Scenario('the download of the speech model can be cancelled', ({ Given, When, Then, And }) => {
    Given('an open conversation', () => undefined)
    And('I attached {string} and {string}, both waiting for the speech model {string} of {int} bytes', waitingForModel)
    And('I chose to download the speech model on the chip {string}', async (ctx, name: string) => {
      await choseDownload(ctx, name)
      speechModel({ state: 'running', percent: 10 })
    })
    When('I choose {string} on the chip {string}', chooseOnChip)
    Then('the speech model download is cancelled', () => {
      expect(backend.calls.downloadsCancelled).toBe(1)
      expect(backend.calls.cancelled).toEqual([])
    })
  })

  Scenario('a failed download of the speech model offers Retry', ({ Given, When, Then, And }) => {
    Given('an open conversation', () => undefined)
    And('I attached {string} and {string}, both waiting for the speech model {string} of {int} bytes', waitingForModel)
    And('I chose to download the speech model on the chip {string}', choseDownload)
    When('the speech model download fails with {string}', (_ctx, code: string) => {
      speechModel({ state: 'failed', error: { code, params: {} } })
    })
    Then('the chip {string} offers {string}', offers)
  })

  Scenario('the card of a sent recording shows its duration and its transcript, read-only', ({ Given, When, Then, And }) => {
    Given('a reopened conversation whose turn {string} holds {string} of {int} seconds', (_ctx, text: string, name: string, seconds: number) =>
      reopen(text, [media(name, { available: true, durationSeconds: seconds })]),
    )
    When('I choose {string} on the card {string}', async (_ctx, label: string, name: string) => {
      await user.click(cardButton(name, label))
    })
    Then('the transcript of {string} is asked for, in this conversation', (_ctx, name: string) => {
      expect(backend.calls.transcripts).toEqual([`c1/id-${name}`])
    })
    And('a dialog titled {string} and {string} shows the lines:', async (_ctx, name: string, duration: string, table: Record<string, string>[]) => {
      const dialog = await screen.findByRole('dialog')
      const title = within(dialog).getByRole('heading')
      expect(title).toHaveTextContent(name)
      expect(title).toHaveTextContent(duration)
      for (const row of table) {
        const line = row['line'] ?? ''
        expect(await within(dialog).findByText(line, { normalizer: (s) => s.trim().replace(/\s+/g, ' ') })).toBeVisible()
      }
    })
    And('the dialog offers nothing to edit or copy', () => {
      const dialog = screen.getByRole('dialog')
      expect(within(dialog).queryByRole('textbox')).toBeNull()
      expect(within(dialog).queryByRole('button', { name: /copy|copier/i })).toBeNull()
    })
  })

  Scenario('the progress on the chip is translated', ({ Given, When, Then, And }) => {
    Given('an open conversation, in {string}', opensIn)
    And('I attached {string}, an MP3 file', attached)
    When('the transcription of {string} reaches {int}%', (_ctx, name: string, percent: number) => {
      progress(name, { state: 'running', percent })
    })
    Then('the chip {string} shows {string}', shows)
  })

  Scenario('the card is translated', ({ Given, Then }) => {
    Given(
      'a reopened conversation whose turn {string} holds {string} of {int} seconds, in {string}',
      async (_ctx, text: string, name: string, seconds: number, locale: string) => {
        if (!isLocale(locale)) {
          throw new Error(`unknown locale ${locale}`)
        }
        await reopen(text, [media(name, { available: true, durationSeconds: seconds })], locale)
      },
    )
    Then('the card {string} offers {string}', (_ctx, name: string, label: string) => {
      expect(cardButton(name, label)).toBeEnabled()
    })
  })
})
