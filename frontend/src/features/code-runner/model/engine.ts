import { fromBase64, toBase64 } from '@/shared/lib/base64'
import type { IsolatedFrame } from '@/shared/sandbox'

/** A file of a run, its bytes in base64 (wails.CodeFileView). */
export interface CodeRunFile {
  name: string
  data: string | null
}

/** A run as the core hands it over (wails.CodeRunView). */
export interface CodeRunRequest {
  id: string
  code: string
  timeMs: number
  heapBytes: number
  textBytes: number
  /** The cap of the files read back from /out, all together. */
  outputBytes?: number
  /** Copied under /in before the code runs. */
  inputs?: CodeRunFile[] | null
  /** The names under /out read back once it ends. */
  outputs?: string[] | null
}

export type CodeRunOutcome = 'ok' | 'error' | 'memory' | 'timeout' | 'output_limit' | 'output_too_large'

/** A run's result (wails.CodeResultView); stopped: the core stopped it. */
export interface CodeRunResult {
  outcome: CodeRunOutcome
  output: string
  value: string
  error: string
  /** The named outputs the code wrote. */
  files: CodeRunFile[]
  /** The files left in /out without being named: dropped. */
  unnamed: string[]
  unavailable: boolean
  stopped: boolean
}

/** A file as the worker reads it back. */
interface WorkerFile {
  name: string
  data: Uint8Array
}

/** The files of public/pyodide, by path, and what to load from them. */
export interface EngineAssets {
  files: Record<string, ArrayBuffer>
  packages: string[]
  wheels: string[]
}

export interface EngineDeps {
  /** A new isolated frame running the relay script, once it is ready. */
  createFrame: () => Promise<IsolatedFrame>
  loadAssets: () => Promise<EngineAssets>
  /** The worker's and the interpreter's sources, handed to the frame. */
  sources: { worker: string; interpreter: string }
  /** How long an interpreter may take to start; past it, unavailable. */
  bootTimeoutMs?: number
}

interface Prepared {
  frame: Promise<IsolatedFrame>
  heapBytes: number
  /** True once the interpreter waits for its run; false if it cannot start. */
  ready: Promise<boolean>
}

interface Active {
  id: string
  finish: (result: Partial<CodeRunResult>) => void
}

const BOOT_TIMEOUT_MS = 120_000

const empty: CodeRunResult = {
  outcome: 'ok',
  output: '',
  value: '',
  error: '',
  files: [],
  unnamed: [],
  unavailable: false,
  stopped: false,
}

const encoder = new TextEncoder()
const bytesOf = (text: string) => encoder.encode(text).length

/** Cuts text to at most `limit` bytes, saying so. */
function cut(text: string, limit: number): string {
  if (bytesOf(text) <= limit) {
    return text
  }
  return `${text.slice(0, Math.max(0, limit - 64))}\n… (cut at ${String(Math.round(limit / 1024))} KiB)`
}

/**
 * The engine of code.run (ADR 0087): a fresh Pyodide interpreter for every
 * run, in a worker of its own isolated frame, destroyed with the frame once
 * the run ends. The next interpreter is prepared while nothing runs, so
 * that only the first run waits for one to start. Runs go one at a time.
 */
export class CodeEngine {
  readonly #deps: EngineDeps
  #spare: Prepared | undefined
  #active: Active | undefined
  #queue: Promise<unknown> = Promise.resolve()
  #disposed = false

  constructor(deps: EngineDeps) {
    this.#deps = deps
  }

  /** Runs one request, after the ones before it. */
  run(request: CodeRunRequest): Promise<CodeRunResult> {
    const next = this.#queue.then(() => this.#run(request))
    this.#queue = next.catch(() => undefined)
    return next
  }

  /** Destroys the interpreter of a run the core stopped. */
  stop(id: string): void {
    if (this.#active?.id === id) {
      this.#active.finish({ stopped: true })
    }
  }

  /** Destroys every interpreter (the window's interface is going away). */
  dispose(): void {
    this.#disposed = true
    this.#active?.finish({ stopped: true })
    this.#discard(this.#spare)
    this.#spare = undefined
  }

  #prepare(heapBytes: number): Prepared {
    const frame = this.#deps.createFrame()
    return { frame, heapBytes, ready: frame.then((ready) => this.#boot(ready, heapBytes)).catch(() => false) }
  }

  #discard(prepared: Prepared | undefined): void {
    void prepared?.frame.then((frame) => {
      frame.destroy()
    })
  }

  async #boot(frame: IsolatedFrame, heapBytes: number): Promise<boolean> {
    const assets = await this.#deps.loadAssets()
    // Each interpreter gets its own copies, moved to the frame.
    const files: Record<string, ArrayBuffer> = {}
    for (const [path, buffer] of Object.entries(assets.files)) {
      files[path] = buffer.slice(0)
    }
    return new Promise<boolean>((resolve) => {
      const timer = setTimeout(() => {
        stop()
        resolve(false)
      }, this.#deps.bootTimeoutMs ?? BOOT_TIMEOUT_MS)
      const stop = frame.onMessage((message) => {
        const type = (message as { type?: string }).type
        if (type === 'ready' || type === 'unavailable') {
          clearTimeout(timer)
          stop()
          resolve(type === 'ready')
        }
      })
      frame.post(
        {
          type: 'boot',
          workerSource: this.#deps.sources.worker,
          boot: {
            type: 'boot',
            files,
            interpreterSource: this.#deps.sources.interpreter,
            heapBytes,
            packages: assets.packages,
            wheels: assets.wheels,
          },
        },
        Object.values(files),
      )
    })
  }

  async #run(request: CodeRunRequest): Promise<CodeRunResult> {
    let prepared = this.#spare
    this.#spare = undefined
    if (prepared?.heapBytes !== request.heapBytes) {
      this.#discard(prepared)
      prepared = this.#prepare(request.heapBytes)
    }
    const result = await this.#runOn(prepared, request)
    if (!this.#disposed && !result.unavailable) {
      this.#spare = this.#prepare(request.heapBytes)
    }
    return result
  }

  #runOn(prepared: Prepared, request: CodeRunRequest): Promise<CodeRunResult> {
    return new Promise<CodeRunResult>((resolve) => {
      let output = ''
      let done = false
      let timer: ReturnType<typeof setTimeout> | undefined
      let unsubscribe: () => void = () => undefined
      const finish = (partial: Partial<CodeRunResult>) => {
        if (done) {
          return
        }
        done = true
        clearTimeout(timer)
        unsubscribe()
        this.#discard(prepared)
        this.#active = undefined
        resolve({ ...empty, output: cut(output, request.textBytes), ...partial })
      }
      this.#active = { id: request.id, finish }
      void Promise.all([prepared.ready, prepared.frame]).then(
        ([ok, frame]) => {
          if (done) {
            return
          }
          if (!ok) {
            finish({ unavailable: true })
            return
          }
          unsubscribe = frame.onMessage((message) => {
            const data = message as {
              type?: string
              text?: string
              result?: Omit<Partial<CodeRunResult>, 'files'> & { files?: WorkerFile[] }
            }
            if (data.type === 'output' && typeof data.text === 'string') {
              output += data.text
              if (bytesOf(output) > request.textBytes) {
                finish({ outcome: 'output_limit' })
              }
            } else if (data.type === 'result' && data.result !== undefined) {
              finish({
                outcome: data.result.outcome ?? 'error',
                value: cut(data.result.value ?? '', request.textBytes),
                error: cut(data.result.error ?? '', request.textBytes),
                files: (data.result.files ?? []).map((file) => ({ name: file.name, data: toBase64(file.data) })),
                unnamed: data.result.unnamed ?? [],
              })
            }
          })
          // The time cap counts from here: starting the interpreter is free.
          timer = setTimeout(() => {
            finish({ outcome: 'timeout' })
          }, request.timeMs)
          const inputs = (request.inputs ?? []).map((input) => ({ name: input.name, data: fromBase64(input.data) }))
          frame.post(
            {
              type: 'run',
              code: request.code,
              inputs,
              outputs: request.outputs ?? [],
              outputBytes: request.outputBytes ?? 0,
            },
            inputs.map((input) => input.data.buffer),
          )
        },
        () => {
          finish({ unavailable: true })
        },
      )
    })
  }
}
