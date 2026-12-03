/// <reference types="node" />
// The interpreter on the real Pyodide files of public/pyodide (fetched by
// `pnpm run pyodide`, which every test script runs first): the libraries,
// errors, and the heap cap, which a Pyodide upgrade could silently lift.
import { readFile } from 'node:fs/promises'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { bootInterpreter, capHeap, readOutputs, runCode, writeInputs, type Interpreter } from './model/interpreter.js'

const root = fileURLToPath(new URL('../../../public/pyodide/', import.meta.url))

interface Manifest {
  packages: string[]
  wheels: string[]
}

let interpreter: Interpreter
let undoCap: () => void

async function run(code: string) {
  let output = ''
  const outcome = await runCode(interpreter, code, (text) => {
    output += text
  })
  return { ...outcome, output }
}

beforeAll(async () => {
  const manifest = JSON.parse(await readFile(root + 'manifest.json', 'utf8')) as Manifest
  const pyodide = (await import(pathToFileURL(root + 'pyodide.mjs').href)) as {
    loadPyodide: (options: object) => Promise<Interpreter>
  }
  const wheels = await Promise.all(manifest.wheels.map((name) => readFile(root + 'wheels/' + name)))
  undoCap = capHeap(WebAssembly.Memory.prototype, 768 * 1024 * 1024)
  interpreter = await bootInterpreter({
    load: () => pyodide.loadPyodide({ indexURL: root, packageBaseUrl: root + 'packages/' }),
    packages: manifest.packages,
    wheels,
  })
}, 120_000)

afterAll(() => {
  undoCap()
})

describe('interpreter', () => {
  it('returns what the code printed and the value of its last expression', async () => {
    const result = await run('print("rows:", 3)\n6 * 7')
    expect(result).toMatchObject({ outcome: 'ok', output: 'rows: 3\n', value: '42', error: '' })
  })

  it('returns no value for None', async () => {
    expect(await run('x = 1')).toMatchObject({ outcome: 'ok', value: '' })
  })

  it('runs the bundled libraries', async () => {
    const code = [
      'import io, numpy, pandas, openpyxl, docx, pptx, xlsxwriter, matplotlib.pyplot as plt',
      'frame = pandas.DataFrame({"region": ["N", "S", "N"], "units": [1, 2, 3]})',
      'book = openpyxl.Workbook(); book.active.append(["a", 1]); book.save("/out/test.xlsx")',
      'docx.Document().save("/out/test.docx")',
      'pptx.Presentation().save("/out/test.pptx")',
      'figure = plt.figure(); plt.plot([1, 2]); figure.savefig(io.BytesIO(), format="png")',
      'int(frame.groupby("region")["units"].sum()["N"])',
    ].join('\n')
    expect(await run(code)).toMatchObject({ outcome: 'ok', value: '4' })
  })

  it('reads a CSV under /in and writes a workbook under /out, read back by name', async () => {
    writeInputs(interpreter, [{ name: 'sales.csv', data: new TextEncoder().encode('month,total\njan,10\nfeb,32\n') }])
    const code = [
      'import csv, openpyxl',
      'rows = list(csv.DictReader(open("/in/sales.csv")))',
      'book = openpyxl.Workbook()',
      'book.active.append(["total", sum(int(row["total"]) for row in rows)])',
      'book.save("/out/summary.xlsx")',
      'open("/out/debug.txt", "w").write("left behind")',
      'len(rows)',
    ].join('\n')
    expect(await run(code)).toMatchObject({ outcome: 'ok', value: '2' })
    const outputs = readOutputs(interpreter, ['summary.xlsx', 'missing.xlsx'], 50 * 1024 * 1024)
    expect(outputs.tooLarge).toBe(false)
    // This interpreter ran the tests above: their files are unnamed too.
    expect(outputs.unnamed).toContain('debug.txt')
    expect(outputs.unnamed).not.toContain('summary.xlsx')
    expect(outputs.files.map((file) => file.name)).toEqual(['summary.xlsx'])
    const workbook = outputs.files[0]?.data ?? new Uint8Array()
    // A workbook is a zip archive: "PK".
    expect(String.fromCharCode(workbook[0] ?? 0, workbook[1] ?? 0)).toBe('PK')
    // It reads back as the workbook the code wrote.
    writeInputs(interpreter, [{ name: 'summary.xlsx', data: workbook }])
    expect(await run('import openpyxl\nopenpyxl.load_workbook("/in/summary.xlsx").active["B1"].value')).toMatchObject({
      outcome: 'ok',
      value: '42',
    })
    expect(readOutputs(interpreter, ['summary.xlsx'], 10)).toMatchObject({ files: [], tooLarge: true })
  })

  it('returns a library that is not bundled as an error the model reads', async () => {
    const result = await run('import requests')
    expect(result.outcome).toBe('error')
    expect(result.error).toContain("ModuleNotFoundError: No module named 'requests'")
    expect(result.error).not.toContain('_pyodide')
  })

  it('reaches no network', async () => {
    const result = await run('import urllib.request\nurllib.request.urlopen("https://example.com", timeout=5)')
    expect(result.outcome).toBe('error')
  })

  it('runs no command', async () => {
    const result = await run('import subprocess\nsubprocess.run(["ls"])')
    expect(result.outcome).toBe('error')
  })

  it('stops the heap at its cap with a MemoryError, and stays usable', async () => {
    const result = await run('blocks = []\nwhile True:\n    blocks.append(bytearray(64 * 1024 * 1024))')
    expect(result.outcome).toBe('memory')
    expect(result.error).toContain('MemoryError')
    expect(await run('del blocks\n1 + 1')).toMatchObject({ outcome: 'ok', value: '2' })
  })
})
