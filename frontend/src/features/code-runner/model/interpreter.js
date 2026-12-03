// The Python interpreter of code.run (ADR 0087). Plain JavaScript: the
// worker of the isolated frame imports it from its text, and the tests run
// it under Node with the same Pyodide files.

const PAGE_BYTES = 65536

/** The libraries imported while the interpreter waits for its run. */
const PRELOAD = 'import matplotlib\nmatplotlib.use("Agg")\nimport matplotlib.pyplot, numpy, pandas\n'

/**
 * Caps the WebAssembly heap: Emscripten grows it through Memory.grow and
 * turns a refusal into a failed allocation, which Python raises as
 * MemoryError. Call it before Pyodide loads. Returns the undo.
 */
export function capHeap(memoryPrototype, capBytes) {
  const grow = memoryPrototype.grow
  memoryPrototype.grow = function capped(pages) {
    if (this.buffer.byteLength + pages * PAGE_BYTES > capBytes) {
      throw new RangeError('the heap cap is reached')
    }
    return grow.call(this, pages)
  }
  return () => {
    memoryPrototype.grow = grow
  }
}

/**
 * Starts an interpreter with the bundled packages, the pure-Python wheels
 * unpacked, /in and /out created, and the heavy libraries imported.
 * `load` is Pyodide's loadPyodide bound to its options.
 */
export async function bootInterpreter({ load, packages, wheels, preload = true }) {
  const pyodide = await load()
  await pyodide.loadPackage(packages, { messageCallback: () => {}, errorCallback: () => {} })
  for (const wheel of wheels) {
    // A plain Uint8Array: Pyodide refuses its subclasses (Node's Buffer).
    pyodide.unpackArchive(new Uint8Array(wheel), 'wheel')
  }
  pyodide.FS.mkdirTree('/in')
  pyodide.FS.mkdirTree('/out')
  if (preload) {
    await pyodide.runPythonAsync(PRELOAD)
  }
  return pyodide
}

/** The representation of a run's last value, empty for None. */
function represent(value) {
  if (value === undefined || value === null) {
    return ''
  }
  if (typeof value === 'object' && typeof value.destroy === 'function') {
    const text = value.toString()
    value.destroy()
    return text
  }
  return String(value)
}

/** The end of a traceback, without Pyodide's own frames above the code's. */
function traceback(error) {
  const text = String(error && error.message ? error.message : error)
  const start = text.indexOf('File "<exec>"')
  return start >= 0 ? 'Traceback (most recent call last):\n  ' + text.slice(start) : text
}

/**
 * Runs code once. Each printed chunk goes to onOutput as it comes, so that
 * a run stopped by a cap still tells what it printed. Returns the outcome,
 * the representation of the last value, and the error.
 */
export async function runCode(pyodide, code, onOutput) {
  const write = (text) => onOutput(text + '\n')
  pyodide.setStdout({ batched: write })
  pyodide.setStderr({ batched: write })
  try {
    const value = await pyodide.runPythonAsync(code)
    return { outcome: 'ok', value: represent(value), error: '' }
  } catch (error) {
    const text = traceback(error)
    const memory = /(^|\n)MemoryError\b[^\n]*\n?$/.test(text)
    return { outcome: memory ? 'memory' : 'error', value: '', error: text }
  }
}

/** Copies the inputs of a run under /in, by their file names. */
export function writeInputs(pyodide, inputs) {
  for (const input of inputs) {
    pyodide.FS.writeFile('/in/' + input.name, input.data)
  }
}

/**
 * Reads back the files a run named among those the code left in /out: the
 * others are listed as unnamed, never read. Past `limitBytes` all together,
 * none is read and tooLarge says so. A named file the code did not write is
 * missing from the files.
 */
export function readOutputs(pyodide, names, limitBytes) {
  const left = pyodide.FS.readdir('/out').filter((entry) => entry !== '.' && entry !== '..')
  const named = []
  const unnamed = []
  let total = 0
  for (const entry of left) {
    const path = '/out/' + entry
    const isFile = pyodide.FS.isFile(pyodide.FS.stat(path).mode)
    if (!names.includes(entry) || !isFile) {
      unnamed.push(entry)
      continue
    }
    named.push(path)
    total += pyodide.FS.stat(path).size
  }
  if (total > limitBytes) {
    return { files: [], unnamed, tooLarge: true }
  }
  const files = named.map((path) => ({ name: path.slice('/out/'.length), data: pyodide.FS.readFile(path) }))
  return { files, unnamed, tooLarge: false }
}
