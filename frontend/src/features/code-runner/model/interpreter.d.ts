/** A Pyodide interpreter, as far as the engine uses it. */
export interface Interpreter {
  loadPackage: (names: string[], options?: object) => Promise<unknown>
  unpackArchive: (buffer: ArrayBuffer | Uint8Array, format: string) => void
  runPythonAsync: (code: string) => Promise<unknown>
  setStdout: (options: { batched: (text: string) => void }) => void
  setStderr: (options: { batched: (text: string) => void }) => void
  FS: {
    mkdirTree: (path: string) => void
    writeFile: (path: string, data: Uint8Array) => void
    readFile: (path: string) => Uint8Array
    readdir: (path: string) => string[]
    stat: (path: string) => { mode: number; size: number }
    isFile: (mode: number) => boolean
  }
}

/** A file given to a run or read back from it. */
export interface RunFile {
  name: string
  data: Uint8Array
}

export interface RunOutputs {
  files: RunFile[]
  unnamed: string[]
  tooLarge: boolean
}

export interface RunOutcome {
  outcome: 'ok' | 'error' | 'memory'
  value: string
  error: string
}

export function capHeap(memoryPrototype: WebAssembly.Memory, capBytes: number): () => void

export function bootInterpreter(options: {
  load: () => Promise<Interpreter>
  packages: string[]
  wheels: (ArrayBuffer | Uint8Array)[]
  preload?: boolean
}): Promise<Interpreter>

export function runCode(interpreter: Interpreter, code: string, onOutput: (text: string) => void): Promise<RunOutcome>

export function writeInputs(interpreter: Interpreter, inputs: RunFile[]): void

export function readOutputs(interpreter: Interpreter, names: string[], limitBytes: number): RunOutputs
