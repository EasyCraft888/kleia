import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { IsolatedFrame } from '@/shared/sandbox'
import { CodeEngine, type CodeRunRequest, type EngineAssets } from './model/engine'

/** A frame that plays the worker's part as each test says. */
class FakeFrame implements IsolatedFrame {
  listeners = new Set<(message: unknown) => void>()
  posted: { message: unknown; transfer: Transferable[] }[] = []
  destroyed = false
  post = (message: unknown, transfer: Transferable[] = []) => {
    this.posted.push({ message, transfer })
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
  sent(type: string) {
    return this.posted.filter((entry) => (entry.message as { type: string }).type === type)
  }
}

const assets: EngineAssets = {
  files: { 'pyodide.mjs': new ArrayBuffer(4), 'wheels/a.whl': new ArrayBuffer(8) },
  packages: ['numpy'],
  wheels: ['a.whl'],
}

const request = (overrides: Partial<CodeRunRequest> = {}): CodeRunRequest => ({
  id: 'r1',
  code: 'print(1)',
  timeMs: 1000,
  heapBytes: 1 << 30,
  textBytes: 64 * 1024,
  ...overrides,
})

let frames: FakeFrame[]
let engine: CodeEngine

/** Lets the engine's promises settle. */
const settle = () => vi.advanceTimersByTimeAsync(0)

async function bootedFrame(index: number, ready = true): Promise<FakeFrame> {
  await settle()
  const frame = frames[index]
  if (frame === undefined) {
    throw new Error(`no frame ${String(index)}`)
  }
  frame.say({ type: ready ? 'ready' : 'unavailable', error: 'no wasm' })
  await settle()
  return frame
}

beforeEach(() => {
  vi.useFakeTimers()
  frames = []
  engine = new CodeEngine({
    createFrame: () => {
      const frame = new FakeFrame()
      frames.push(frame)
      return Promise.resolve(frame)
    },
    loadAssets: () => Promise.resolve(assets),
    sources: { worker: 'worker source', interpreter: 'interpreter source' },
    bootTimeoutMs: 5000,
  })
})

afterEach(() => {
  engine.dispose()
  vi.useRealTimers()
})

describe('code engine', () => {
  it('boots an interpreter with copies of the files, runs the code and returns what it printed', async () => {
    const result = engine.run(request())
    const frame = await bootedFrame(0)
    const [boot] = frame.sent('boot')
    const message = boot?.message as {
      workerSource: string
      boot: {
        files: Record<string, ArrayBuffer>
        heapBytes: number
        interpreterSource: string
        packages: string[]
        wheels: string[]
      }
    }
    expect(message.workerSource).toBe('worker source')
    expect(message.boot).toMatchObject({
      heapBytes: 1 << 30,
      interpreterSource: 'interpreter source',
      packages: ['numpy'],
      wheels: ['a.whl'],
    })
    // Copies, moved to the frame: the engine keeps its own for the next one.
    expect(message.boot.files['pyodide.mjs']).not.toBe(assets.files['pyodide.mjs'])
    expect(boot?.transfer).toHaveLength(2)

    expect(frame.sent('run')[0]?.message).toEqual({
      type: 'run',
      code: 'print(1)',
      inputs: [],
      outputs: [],
      outputBytes: 0,
    })
    frame.say({ type: 'output', text: 'rows: 3\n' })
    frame.say({ type: 'result', result: { outcome: 'ok', value: '42', error: '' } })
    await expect(result).resolves.toMatchObject({ outcome: 'ok', output: 'rows: 3\n', value: '42', stopped: false })
  })

  it('moves the inputs to the frame and returns the outputs it read back, in base64', async () => {
    const result = engine.run(
      request({
        inputs: [{ name: 'sales.csv', data: btoa('month,total') }],
        outputs: ['summary.xlsx'],
        outputBytes: 50 << 20,
      }),
    )
    const frame = await bootedFrame(0)
    const [run] = frame.sent('run')
    const message = run?.message as {
      inputs: { name: string; data: Uint8Array }[]
      outputs: string[]
      outputBytes: number
    }
    expect(message.inputs[0]?.name).toBe('sales.csv')
    expect(new TextDecoder().decode(message.inputs[0]?.data)).toBe('month,total')
    expect(message.outputs).toEqual(['summary.xlsx'])
    expect(message.outputBytes).toBe(50 << 20)
    expect(run?.transfer).toHaveLength(1)
    frame.say({
      type: 'result',
      result: {
        outcome: 'ok',
        value: '',
        error: '',
        files: [{ name: 'summary.xlsx', data: new TextEncoder().encode('PK summary') }],
        unnamed: ['debug.png'],
      },
    })
    await expect(result).resolves.toMatchObject({
      outcome: 'ok',
      files: [{ name: 'summary.xlsx', data: btoa('PK summary') }],
      unnamed: ['debug.png'],
    })
  })

  it('returns no file for a run that ends without', async () => {
    const result = engine.run(request())
    const frame = await bootedFrame(0)
    frame.say({ type: 'result', result: { outcome: 'output_too_large', value: '', error: '' } })
    await expect(result).resolves.toMatchObject({ outcome: 'output_too_large', files: [], unnamed: [] })
  })

  it('destroys the interpreter after each run and prepares the next one', async () => {
    const first = engine.run(request())
    const frame = await bootedFrame(0)
    frame.say({ type: 'result', result: { outcome: 'ok', value: '', error: '' } })
    await first
    expect(frame.destroyed).toBe(true)
    await settle()
    expect(frames).toHaveLength(2)

    const second = engine.run(request({ id: 'r2' }))
    const spare = await bootedFrame(1)
    expect(spare.sent('run')).toHaveLength(1)
    spare.say({ type: 'result', result: { outcome: 'ok', value: '', error: '' } })
    await second
    expect(spare.destroyed).toBe(true)
  })

  it('stops a run past its time and destroys its interpreter', async () => {
    const result = engine.run(request({ timeMs: 500 }))
    const frame = await bootedFrame(0)
    frame.say({ type: 'output', text: 'step 1\n' })
    await vi.advanceTimersByTimeAsync(500)
    await expect(result).resolves.toMatchObject({ outcome: 'timeout', output: 'step 1\n' })
    expect(frame.destroyed).toBe(true)
  })

  it('does not count the start of the interpreter in the time', async () => {
    const result = engine.run(request({ timeMs: 500 }))
    await vi.advanceTimersByTimeAsync(2000)
    const frame = await bootedFrame(0)
    frame.say({ type: 'result', result: { outcome: 'ok', value: '1', error: '' } })
    await expect(result).resolves.toMatchObject({ outcome: 'ok' })
  })

  it('stops a run that prints past its cap', async () => {
    const result = engine.run(request({ textBytes: 10 }))
    const frame = await bootedFrame(0)
    frame.say({ type: 'output', text: 'aaaaaaaaaaaaaaaaaaaa\n' })
    await expect(result).resolves.toMatchObject({ outcome: 'output_limit' })
    expect(frame.destroyed).toBe(true)
  })

  it('cuts a result or an error past the text cap', async () => {
    const result = engine.run(request({ textBytes: 2048 }))
    const frame = await bootedFrame(0)
    frame.say({ type: 'result', result: { outcome: 'error', value: '', error: 'x'.repeat(5000) } })
    const { error } = await result
    expect(error.length).toBeLessThan(2100)
    expect(error).toContain('cut at 2 KiB')
  })

  it('destroys the interpreter of a run the core stopped', async () => {
    const result = engine.run(request())
    const frame = await bootedFrame(0)
    engine.stop('another run')
    expect(frame.destroyed).toBe(false)
    engine.stop('r1')
    await expect(result).resolves.toMatchObject({ stopped: true })
    expect(frame.destroyed).toBe(true)
  })

  it('says unavailable when the interpreter cannot start, and keeps no spare', async () => {
    const result = engine.run(request())
    await bootedFrame(0, false)
    await expect(result).resolves.toMatchObject({ unavailable: true })
    await settle()
    expect(frames).toHaveLength(1)
  })

  it('says unavailable when the interpreter never starts', async () => {
    const result = engine.run(request())
    await settle()
    await vi.advanceTimersByTimeAsync(5000)
    await expect(result).resolves.toMatchObject({ unavailable: true })
  })

  it('says unavailable when the assets cannot be read', async () => {
    const broken = new CodeEngine({
      createFrame: () => Promise.resolve(new FakeFrame()),
      loadAssets: () => Promise.reject(new Error('HTTP 404')),
      sources: { worker: '', interpreter: '' },
    })
    await expect(broken.run(request())).resolves.toMatchObject({ unavailable: true })
  })

  it('prepares a new interpreter when the heap cap changes', async () => {
    const first = engine.run(request())
    const frame = await bootedFrame(0)
    frame.say({ type: 'result', result: { outcome: 'ok', value: '', error: '' } })
    await first
    await settle()
    const second = engine.run(request({ id: 'r2', heapBytes: 512 * 1024 * 1024 }))
    await settle()
    expect(frames[1]?.destroyed).toBe(true)
    const other = await bootedFrame(2)
    expect((other.sent('boot')[0]?.message as { boot: { heapBytes: number } }).boot.heapBytes).toBe(512 * 1024 * 1024)
    other.say({ type: 'result', result: { outcome: 'ok', value: '', error: '' } })
    await second
  })

  it('runs one request at a time, in order', async () => {
    const first = engine.run(request({ id: 'r1', code: 'first' }))
    const second = engine.run(request({ id: 'r2', code: 'second' }))
    const frame = await bootedFrame(0)
    expect(frame.sent('run')).toHaveLength(1)
    frame.say({ type: 'result', result: { outcome: 'ok', value: '1', error: '' } })
    await first
    const next = await bootedFrame(1)
    expect(next.sent('run')[0]?.message).toEqual({
      type: 'run',
      code: 'second',
      inputs: [],
      outputs: [],
      outputBytes: 0,
    })
    next.say({ type: 'result', result: { outcome: 'ok', value: '2', error: '' } })
    await expect(second).resolves.toMatchObject({ value: '2' })
  })

  it('destroys everything when disposed', async () => {
    const result = engine.run(request())
    await bootedFrame(0)
    engine.dispose()
    await expect(result).resolves.toMatchObject({ stopped: true })
    await settle()
    expect(frames.every((frame) => frame.destroyed)).toBe(true)
  })
})
