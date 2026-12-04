/// <reference types="node" />
// The worker's own text (ADR 0087), run in a Node context that plays the
// worker's global scope: its fetch shim answers Pyodide from memory whatever
// form the address takes (WebKit fetches the .wasm with a URL), and a boot
// that fails outside any awaited promise is reported at once.
import { runInContext, createContext, constants } from 'node:vm'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { sources } from './model/sources'

/** Stands in for loadPyodide: each test decides what Pyodide does. */
type PyodideDouble = (options: { indexURL: string }) => Promise<unknown>

declare global {
  var pyodideDouble: PyodideDouble | undefined
}

const encode = (text: string) => new TextEncoder().encode(text)

/** The worker's modules arrive as text: they are imported from data URLs. */
class TextBlob {
  constructor(readonly parts: string[]) {}
}
/** The worker's only use of URL: a module's text becomes a data URL. */
const workerURL = {
  createObjectURL: (blob: TextBlob) =>
    'data:text/javascript;base64,' + Buffer.from(blob.parts.join('')).toString('base64'),
}

const interpreterSource = `
export const capHeap = () => {}
export const bootInterpreter = ({ load }) => load()
`

interface Scope {
  self?: Scope
  onmessage?: (event: { data: unknown }) => void
  fetch: (input: unknown, init?: unknown) => Promise<Response>
}

let posted: { type: string; error?: string }[]
let listeners: Map<string, ((event: unknown) => void)[]>
let networkFetch: ReturnType<typeof vi.fn>
let scope: Scope

function dispatch(type: string, event: unknown) {
  for (const listener of listeners.get(type) ?? []) {
    listener(event)
  }
}

function boot(files: Record<string, Uint8Array>) {
  scope.onmessage?.({
    data: {
      type: 'boot',
      files: {
        'pyodide.mjs': encode('export const loadPyodide = (options) => globalThis.pyodideDouble(options)'),
        'pyodide.asm.mjs': encode('export default () => {}'),
        'pyodide-lock.json': encode('{}'),
        ...files,
      },
      interpreterSource,
      heapBytes: 1 << 30,
      packages: [],
      wheels: [],
    },
  })
}

/** Lets the boot's imports and promises settle. */
const settle = () =>
  vi.waitFor(() => {
    expect(posted.length).toBeGreaterThan(0)
  })

beforeEach(() => {
  posted = []
  listeners = new Map()
  networkFetch = vi.fn(() => Promise.resolve(new Response('network')))
  scope = {
    fetch: networkFetch,
    postMessage: (message: { type: string; error?: string }) => posted.push(message),
    addEventListener: (type: string, listener: (event: unknown) => void) => {
      listeners.set(type, [...(listeners.get(type) ?? []), listener])
    },
    Request,
    Response,
    URL: workerURL,
    Blob: TextBlob,
    TextDecoder,
    WebAssembly,
  } as Scope
  scope.self = scope
  createContext(scope)
  runInContext(sources.worker, scope, {
    importModuleDynamically: constants.USE_MAIN_CONTEXT_DEFAULT_LOADER,
  })
})

afterEach(() => {
  globalThis.pyodideDouble = undefined
})

describe('the fetch shim', () => {
  it('serves a file named by a string, a URL or a Request, and 404s an unknown one', async () => {
    const answers: { status: number; type: string | null; text: string }[] = []
    let missing: { status: number; text: string } | undefined
    globalThis.pyodideDouble = async ({ indexURL }) => {
      for (const input of [
        indexURL + 'pyodide.asm.wasm',
        new URL('pyodide.asm.wasm', indexURL),
        new Request(indexURL + 'packages/numpy.whl'),
      ]) {
        const response = await scope.fetch(input)
        answers.push({
          status: response.status,
          type: response.headers.get('Content-Type'),
          text: await response.text(),
        })
      }
      const response = await scope.fetch(new URL('missing.whl', indexURL))
      missing = { status: response.status, text: await response.text() }
      return {}
    }
    boot({ 'pyodide.asm.wasm': encode('wasm'), 'packages/numpy.whl': encode('wheel') })
    await settle()

    expect(posted).toEqual([{ type: 'ready' }])
    expect(answers).toEqual([
      { status: 200, type: 'application/wasm', text: 'wasm' },
      { status: 200, type: 'application/wasm', text: 'wasm' },
      { status: 200, type: 'application/octet-stream', text: 'wheel' },
    ])
    expect(missing).toMatchObject({ status: 404, text: '' })
    expect(networkFetch).not.toHaveBeenCalled()
  })

  it('leaves an address outside the base address to the real fetch', async () => {
    const address = new URL('https://example.test/file')
    await scope.fetch(address)
    expect(networkFetch).toHaveBeenCalledWith(address, undefined)
  })
})

describe('a failing boot', () => {
  it('reports the engine unavailable once, on an unhandled rejection before ready', async () => {
    let started = false
    globalThis.pyodideDouble = () => {
      started = true
      // Emscripten's failure in WebKit: loadPyodide never settles.
      return new Promise(() => undefined)
    }
    boot({})
    await vi.waitFor(() => {
      expect(started).toBe(true)
    })
    expect(posted).toEqual([])

    dispatch('unhandledrejection', { reason: new TypeError('url is undefined') })
    dispatch('error', { error: new Error('wasm instantiation failed!') })

    expect(posted).toHaveLength(1)
    expect(posted[0]?.type).toBe('unavailable')
    expect(posted[0]?.error).toContain('url is undefined')
  })

  it('ignores an unhandled rejection once ready', async () => {
    globalThis.pyodideDouble = () => Promise.resolve({})
    boot({})
    await settle()

    dispatch('unhandledrejection', { reason: new Error('late') })

    expect(posted).toEqual([{ type: 'ready' }])
  })

  it('reports an error event before ready', () => {
    dispatch('error', { message: 'script error' })
    expect(posted).toEqual([{ type: 'unavailable', error: 'script error' }])
  })
})
