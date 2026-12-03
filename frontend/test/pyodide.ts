/// <reference types="node" />
// Boots the interpreter of code.run on the real Pyodide files of
// public/pyodide (fetched by `pnpm run pyodide`, which every test script
// runs first), for the engine's Node tests (Vitest "engine" project), with
// the heap capped as in the app. This file lives outside src/: it belongs
// to no layer of the feature architecture (kleia/feature-boundaries rule).
import { readFile } from 'node:fs/promises'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { bootInterpreter, capHeap, type Interpreter } from '../src/features/code-runner/model/interpreter.js'

const root = fileURLToPath(new URL('../public/pyodide/', import.meta.url))

interface Manifest {
  packages: string[]
  wheels: string[]
}

/** The interpreter, and the function that lifts the heap cap again. */
export interface BootedPyodide {
  interpreter: Interpreter
  undoCap: () => void
}

export async function bootPyodide(): Promise<BootedPyodide> {
  const manifest = JSON.parse(await readFile(root + 'manifest.json', 'utf8')) as Manifest
  const pyodide = (await import(pathToFileURL(root + 'pyodide.mjs').href)) as {
    loadPyodide: (options: object) => Promise<Interpreter>
  }
  const wheels = await Promise.all(manifest.wheels.map((name) => readFile(root + 'wheels/' + name)))
  const undoCap = capHeap(WebAssembly.Memory.prototype, 768 * 1024 * 1024)
  const interpreter = await bootInterpreter({
    load: () => pyodide.loadPyodide({ indexURL: root, packageBaseUrl: root + 'packages/' }),
    packages: manifest.packages,
    wheels,
  })
  return { interpreter, undoCap }
}
