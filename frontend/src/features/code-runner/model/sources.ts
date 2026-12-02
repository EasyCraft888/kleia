// The scripts handed to the isolated frame as text (ADR 0087): they run
// there, never in Kleia's document.
import frameScript from './frame.js?raw'
import interpreterSource from './interpreter.js?raw'
import workerSource from './worker.js?raw'

export const sources = { frame: frameScript, worker: workerSource, interpreter: interpreterSource }
