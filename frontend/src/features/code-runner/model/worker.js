// The worker that holds one Python interpreter (ADR 0087). It is started by
// the isolated frame from this text, receives every byte it needs in its
// boot message, and reads nothing from the network: Pyodide's own fetches
// are answered from memory. The frame's policy forbids any other request.
/* global self */
const BASE = 'https://pyodide.invalid/'
let files = {}
let interpreter = null
let api = null
let settled = false

// Pyodide fetches with a string, a URL (WebKit fetches its .wasm so) or a
// Request: all three name the file.
const addressOf = (input) => (input instanceof Request ? input.url : String(input))

const realFetch = self.fetch.bind(self)
self.fetch = async (input, init) => {
  const url = addressOf(input)
  if (!url.startsWith(BASE)) {
    return realFetch(input, init)
  }
  const bytes = files[url.slice(BASE.length)]
  if (bytes === undefined) {
    return new Response('', { status: 404 })
  }
  const type = url.endsWith('.wasm') ? 'application/wasm' : 'application/octet-stream'
  return new Response(bytes, { status: 200, headers: { 'Content-Type': type } })
}

const moduleFrom = (source) => import(URL.createObjectURL(new Blob([source], { type: 'text/javascript' })))
const moduleOf = (name) => moduleFrom(new TextDecoder().decode(files[name]))

// Reports a failed boot once. Emscripten can fail where no promise of
// loadPyodide rejects (an unhandled rejection), which would otherwise leave
// the engine waiting out its boot timeout.
function unavailable(error) {
  if (settled) {
    return
  }
  settled = true
  self.postMessage({ type: 'unavailable', error: String(error && error.stack ? error.stack : error) })
}

self.addEventListener('unhandledrejection', (event) => unavailable(event.reason))
self.addEventListener('error', (event) => unavailable(event.error || event.message))

async function boot(message) {
  files = message.files
  api = await moduleFrom(message.interpreterSource)
  // Before Pyodide allocates anything.
  api.capHeap(WebAssembly.Memory.prototype, message.heapBytes)
  const { loadPyodide } = await moduleOf('pyodide.mjs')
  const createPyodideModule = (await moduleOf('pyodide.asm.mjs')).default
  interpreter = await api.bootInterpreter({
    load: () =>
      loadPyodide({
        indexURL: BASE,
        createPyodideModule,
        lockFileContents: new TextDecoder().decode(files['pyodide-lock.json']),
        packageBaseUrl: BASE + 'packages/',
      }),
    packages: message.packages,
    wheels: message.wheels.map((name) => files['wheels/' + name]),
  })
  files = {}
  if (settled) {
    return
  }
  settled = true
  self.postMessage({ type: 'ready' })
}

async function run(message) {
  api.writeInputs(interpreter, message.inputs || [])
  const result = await api.runCode(interpreter, message.code, (text) => {
    self.postMessage({ type: 'output', text })
  })
  const outputs = api.readOutputs(interpreter, message.outputs || [], message.outputBytes)
  result.files = outputs.files
  result.unnamed = outputs.unnamed
  if (outputs.tooLarge) {
    result.outcome = 'output_too_large'
  }
  self.postMessage(
    { type: 'result', result },
    outputs.files.map((file) => file.data.buffer),
  )
}

self.onmessage = (event) => {
  const message = event.data
  if (message.type === 'boot') {
    boot(message).catch(unavailable)
  } else if (message.type === 'run') {
    run(message).catch((error) => {
      self.postMessage({ type: 'result', result: { outcome: 'error', value: '', error: String(error) } })
    })
  }
}
