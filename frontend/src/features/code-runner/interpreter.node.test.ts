/// <reference types="node" />
// The interpreter on the real Pyodide files of public/pyodide (fetched by
// `pnpm run pyodide`, which every test script runs first): the libraries,
// errors, and the heap cap, which a Pyodide upgrade could silently lift; and
// the spreadsheet a model is taught to build and change (F7-7). With
// KLEIA_SAMPLE_DIR set, the workbooks are written there, to open by hand.
import { mkdir, readFile, writeFile } from 'node:fs/promises'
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

// The workbook the tool descriptions teach (F7-7): several sheets, typed
// cells, formulas the application computes on open, number formats.
const buildBudget = String.raw`
import datetime, openpyxl
from openpyxl.styles import Font
book = openpyxl.Workbook()
budget = book.active
budget.title = "Budget"
budget.append(["Item", "Amount", "Due"])
budget.append(["Rent", 1200, datetime.date(2026, 1, 1)])
budget.append(["Food", 450.5, datetime.date(2026, 1, 15)])
budget.append(["Total", "=SUM(B2:B3)"])
for cell in budget[1]:
    cell.font = Font(bold=True)
for row in range(2, 5):
    budget.cell(row, 2).number_format = "#,##0.00"
for row in range(2, 4):
    budget.cell(row, 3).number_format = "yyyy-mm-dd"
budget.freeze_panes = "A2"
income = book.create_sheet("Income")
income.append(["Source", "Amount"])
income.append(["Salary", 2500])
income.append(["Total", "=SUM(B2:B2)"])
summary = book.create_sheet("Summary")
summary.append(["Left", "=Income!B3-Budget!B4"])
summary.append(["Spent", "=Budget!B4/Income!B3"])
summary["B2"].number_format = "0.0%"
book.save("/out/budget.xlsx")
`

// What the workbook reads back as, printed as JSON.
const describeWorkbook = (path: string) => String.raw`
import json, openpyxl
book = openpyxl.load_workbook("${path}")
print(json.dumps({
    "sheets": book.sheetnames,
    "cells": {f"{sheet.title}!{cell.coordinate}": [type(cell.value).__name__, cell.value if isinstance(cell.value, (int, float, str)) else str(cell.value), cell.number_format]
              for sheet in book for row in sheet.iter_rows() for cell in row if cell.value is not None},
    "frozen": book["Budget"].freeze_panes,
    "bold": book["Budget"]["A1"].font.b,
}))
`

// A change as the descriptions teach it: the artifact as an input, a cell
// changed, a row inserted, the formulas that cover it rewritten.
const changeBudget = String.raw`
import openpyxl
book = openpyxl.load_workbook("/in/budget.xlsx")
budget = book["Budget"]
budget["B2"] = 1250
budget.insert_rows(4)
budget["A4"], budget["B4"] = "Transport", 80
budget["B4"].number_format = "#,##0.00"
budget["B5"] = "=SUM(B2:B4)"
book["Summary"]["B1"] = "=Income!B3-Budget!B5"
book["Summary"]["B2"] = "=Budget!B5/Income!B3"
book.save("/out/budget.xlsx")
`

interface Workbook {
  sheets: string[]
  cells: Record<string, [string, unknown, string]>
  frozen: string
  bold: boolean
}

async function reload(data: Uint8Array): Promise<Workbook> {
  writeInputs(interpreter, [{ name: 'budget.xlsx', data }])
  const result = await run(describeWorkbook('/in/budget.xlsx'))
  expect(result).toMatchObject({ outcome: 'ok', error: '' })
  return JSON.parse(result.output) as Workbook
}

function produced(): Uint8Array {
  const outputs = readOutputs(interpreter, ['budget.xlsx'], 50 * 1024 * 1024)
  expect(outputs.files.map((file) => file.name)).toEqual(['budget.xlsx'])
  return outputs.files[0]?.data ?? new Uint8Array()
}

async function keepSample(name: string, data: Uint8Array) {
  const folder = process.env['KLEIA_SAMPLE_DIR']
  if (!folder) return
  await mkdir(folder, { recursive: true })
  await writeFile(folder + '/' + name, data)
}

describe('a spreadsheet', () => {
  let original: Uint8Array

  it('is built with several sheets, typed cells, formulas and number formats', async () => {
    expect(await run(buildBudget)).toMatchObject({ outcome: 'ok', error: '' })
    original = produced()
    await keepSample('budget.xlsx', original)
    const workbook = await reload(original)
    expect(workbook.sheets).toEqual(['Budget', 'Income', 'Summary'])
    expect(workbook.cells).toMatchObject({
      'Budget!A1': ['str', 'Item', 'General'],
      'Budget!B2': ['int', 1200, '#,##0.00'],
      'Budget!B3': ['float', 450.5, '#,##0.00'],
      'Budget!C2': ['datetime', '2026-01-01 00:00:00', 'yyyy-mm-dd'],
      'Budget!B4': ['str', '=SUM(B2:B3)', '#,##0.00'],
      'Income!B3': ['str', '=SUM(B2:B2)', 'General'],
      'Summary!B1': ['str', '=Income!B3-Budget!B4', 'General'],
      'Summary!B2': ['str', '=Budget!B4/Income!B3', '0.0%'],
    })
    expect(workbook.frozen).toBe('A2')
    expect(workbook.bold).toBe(true)
  })

  it('is changed from its file and keeps what it held', async () => {
    writeInputs(interpreter, [{ name: 'budget.xlsx', data: original }])
    expect(await run(changeBudget)).toMatchObject({ outcome: 'ok', error: '' })
    const changed = produced()
    await keepSample('budget-changed.xlsx', changed)
    const workbook = await reload(changed)
    expect(workbook.sheets).toEqual(['Budget', 'Income', 'Summary'])
    expect(workbook.cells).toMatchObject({
      'Budget!B2': ['int', 1250, '#,##0.00'],
      'Budget!B3': ['float', 450.5, '#,##0.00'],
      'Budget!C3': ['datetime', '2026-01-15 00:00:00', 'yyyy-mm-dd'],
      'Budget!A4': ['str', 'Transport', 'General'],
      'Budget!B4': ['int', 80, '#,##0.00'],
      'Budget!B5': ['str', '=SUM(B2:B4)', '#,##0.00'],
      'Summary!B1': ['str', '=Income!B3-Budget!B5', 'General'],
      'Summary!B2': ['str', '=Budget!B5/Income!B3', '0.0%'],
    })
    expect(workbook.frozen).toBe('A2')
    expect(workbook.bold).toBe(true)
  })
})
