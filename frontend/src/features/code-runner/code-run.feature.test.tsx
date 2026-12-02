import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor } from '@testing-library/react'
import { expect, vi } from 'vitest'
import { ErrorMessage } from '@/shared/errors'
import type { IsolatedFrame } from '@/shared/sandbox'
import { CodeEngineHost, CodeRunResult } from '.'

const backend = vi.hoisted(() => {
  const queue: { runs: unknown[]; stops: string[] } = { runs: [], stops: [] }
  const listeners = new Set<() => void>()
  return {
    queue,
    listeners,
    started: [] as string[],
    completed: new Map<string, unknown>(),
    stopped: [] as string[],
    service: {
      Queue: vi.fn(() => Promise.resolve(structuredClone(queue))),
      Start: vi.fn((id: string) => {
        backend.started.push(id)
        queue.runs = queue.runs.filter((run) => (run as { id: string }).id !== id)
        return Promise.resolve()
      }),
      Complete: vi.fn((id: string, result: unknown) => {
        backend.completed.set(id, result)
        return Promise.resolve()
      }),
      Stopped: vi.fn((id: string) => {
        backend.stopped.push(id)
        queue.stops = queue.stops.filter((stop) => stop !== id)
        return Promise.resolve()
      }),
    },
    changed: () => {
      for (const listener of listeners) {
        listener()
      }
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/coderunservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, listener: () => void) => {
      if (name !== 'coderuns:changed') {
        return () => undefined
      }
      backend.listeners.add(listener)
      return () => backend.listeners.delete(listener)
    },
  },
}))

/** A frame whose worker answers as the scenario says. */
class ScriptedFrame implements IsolatedFrame {
  listeners = new Set<(message: unknown) => void>()
  destroyed = false
  constructor(private readonly answer: (code: string, frame: ScriptedFrame) => void) {}
  post = (message: unknown) => {
    const data = message as { type: string; code?: string }
    if (data.type === 'boot') {
      queueMicrotask(() => {
        this.say({ type: 'ready' })
      })
    } else if (data.type === 'run' && data.code !== undefined) {
      this.answer(data.code, this)
    }
  }
  onMessage = (listener: (message: unknown) => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }
  destroy = () => {
    this.destroyed = true
  }
  say(message: unknown) {
    for (const listener of [...this.listeners]) {
      listener(message)
    }
  }
}

const feature = await loadFeature('./code-run.feature')

describeFeature(feature, ({ Scenario, ScenarioOutline, BeforeEachScenario }) => {
  let frames: ScriptedFrame[] = []
  let printed = ''

  BeforeEachScenario(() => {
    backend.queue.runs = []
    backend.queue.stops = []
    backend.completed.clear()
    backend.started.length = 0
    backend.stopped.length = 0
    frames = []
    printed = ''
  })

  const deps = {
    createFrame: () => {
      const frame = new ScriptedFrame((code, self) => {
        if (code.startsWith('while True')) {
          return // never ends
        }
        self.say({ type: 'output', text: `${printed}\n` })
        self.say({ type: 'result', result: { outcome: 'ok', value: '', error: '' } })
      })
      frames.push(frame)
      return Promise.resolve(frame)
    },
    loadAssets: () => Promise.resolve({ files: {}, packages: [], wheels: [] }),
    sources: { worker: '', interpreter: '' },
  }

  const queueRun = (id: string, code: string) => {
    backend.queue.runs.push({ id, code, timeMs: 120_000, heapBytes: 1 << 30, textBytes: 65_536 })
  }

  Scenario('the block shows the code and what it printed', ({ Given, Then, And }) => {
    Given('a Python run of {string} that printed {string}', (_ctx, code: string, output: string) => {
      render(<CodeRunResult data={{ code, outcome: 'ok', output: `${output}\n` }} />)
    })
    Then('the block shows the code {string}', (_ctx, code: string) => {
      expect(screen.getByRole('region', { name: 'Python code' })).toHaveTextContent(code)
    })
    And('the block shows the output {string}', (_ctx, output: string) => {
      expect(screen.getByRole('region', { name: 'Output' })).toHaveTextContent(output)
    })
  })

  Scenario('the block shows the value of the last expression', ({ Given, Then }) => {
    Given('a Python run of {string} that returned {string}', (_ctx, code: string, value: string) => {
      render(<CodeRunResult data={{ code, outcome: 'ok', value }} />)
    })
    Then('the block shows the result {string}', (_ctx, value: string) => {
      expect(screen.getByRole('region', { name: 'Result' })).toHaveTextContent(value)
      expect(screen.queryByRole('region', { name: 'Output' })).toBeNull()
    })
  })

  Scenario("the block shows the code's error", ({ Given, Then }) => {
    Given('a Python run of {string} that failed with {string}', (_ctx, code: string, error: string) => {
      render(<CodeRunResult data={{ code, outcome: 'error', error }} />)
    })
    Then('the block shows the error {string}', (_ctx, error: string) => {
      expect(screen.getByRole('region', { name: 'Error' })).toHaveTextContent(error)
    })
  })

  Scenario('a run that printed nothing says so', ({ Given, Then }) => {
    Given('a Python run of {string} that printed nothing', (_ctx, code: string) => {
      render(<CodeRunResult data={{ code, outcome: 'ok' }} />)
    })
    Then('the block says {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
  })

  ScenarioOutline('a run stopped at a cap explains itself', ({ Given, Then }, variables) => {
    Given('a run failed with the code {string} and the parameter <name> = {string}', () => {
      const name = String(variables['name'])
      const params: Record<string, string> = name === 'none' ? {} : { [name]: String(variables['value']) }
      render(<ErrorMessage error={{ code: String(variables['code']), params }} />)
    })
    Then('the error reads {string}', () => {
      expect(screen.getByRole('alert')).toHaveTextContent(String(variables['message']))
    })
  })

  Scenario('the engine runs a queued run and hands its result back', ({ Given, When, Then }) => {
    Given('the core queues the run {string} of {string}', (_ctx, id: string, code: string) => {
      queueRun(id, code)
    })
    When('the engine takes it and Python prints {string}', (_ctx, output: string) => {
      printed = output
      render(<CodeEngineHost deps={deps} />)
    })
    Then('the result of {string} is handed back with the output {string}', async (_ctx, id: string, output: string) => {
      await waitFor(() => {
        expect(backend.completed.get(id)).toMatchObject({ outcome: 'ok', output: `${output}\n`, unavailable: false })
      })
      expect(backend.started).toEqual([id])
      expect(frames[0]?.destroyed).toBe(true)
    })
  })

  Scenario('the engine destroys the interpreter of a run the core stops', ({ Given, And, When, Then }) => {
    Given('the core queues the run {string} of {string}', (_ctx, id: string, code: string) => {
      queueRun(id, code)
    })
    And('the engine is running it', async () => {
      render(<CodeEngineHost deps={deps} />)
      await waitFor(() => {
        expect(frames[0]?.listeners.size).toBeGreaterThan(0)
      })
    })
    When('the core stops {string}', (_ctx, id: string) => {
      backend.queue.stops.push(id)
      backend.changed()
    })
    Then('the engine says {string} is stopped, and hands back no result', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(backend.stopped).toEqual([id])
      })
      expect(frames[0]?.destroyed).toBe(true)
      expect(backend.completed.has(id)).toBe(false)
    })
  })
})
