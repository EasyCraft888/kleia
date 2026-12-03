// The script of the isolated frame that hosts one interpreter (ADR 0087).
// It only relays: the host's messages to the worker, the worker's to the
// host, and destroys the worker when asked. It runs under the frame's
// policy, in an opaque origin, with no access to Kleia's document.
/* global parent */
let worker = null
const toHost = (message, transfer) => parent.postMessage(message, '*', transfer || [])

addEventListener('message', (event) => {
  if (event.source !== parent) {
    return
  }
  const message = event.data
  if (message.type === 'boot') {
    const url = URL.createObjectURL(new Blob([message.workerSource], { type: 'text/javascript' }))
    worker = new Worker(url)
    worker.onmessage = (workerEvent) => {
      const files = (workerEvent.data.result && workerEvent.data.result.files) || []
      toHost(
        workerEvent.data,
        files.map((file) => file.data.buffer),
      )
    }
    worker.onerror = (error) => toHost({ type: 'unavailable', error: 'worker: ' + (error.message || 'failed') })
    const buffers = Object.values(message.boot.files)
    worker.postMessage(message.boot, buffers)
  } else if (message.type === 'run' && worker !== null) {
    worker.postMessage(
      message,
      (message.inputs || []).map((input) => input.data.buffer),
    )
  } else if (message.type === 'kill') {
    if (worker !== null) {
      worker.terminate()
      worker = null
    }
    toHost({ type: 'killed' })
  }
})
toHost({ type: 'frame-ready' })
