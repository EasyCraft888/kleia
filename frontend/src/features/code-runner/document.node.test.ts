/// <reference types="node" />
// A Word document as the model is taught to write it (ADR 0088, "The Office
// kinds"), on the real Pyodide files of public/pyodide: python-docx writes
// it under /out, and it reads back with its built-in styles, its table and
// its emphasis; then a change round trip, the file given back under /in.
// With KLEIA_SAMPLE_DIR set, the files produced are written there, to be
// opened in Word, Pages or LibreOffice.
import { mkdir, readFile, writeFile } from 'node:fs/promises'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { bootInterpreter, capHeap, readOutputs, runCode, writeInputs, type Interpreter } from './model/interpreter.js'

const root = fileURLToPath(new URL('../../../public/pyodide/', import.meta.url))

interface Manifest {
  packages: string[]
  wheels: string[]
}

interface Paragraph {
  style: string
  text: string
  bold: string[]
  italic: string[]
}

interface Contents {
  paragraphs: Paragraph[]
  tables: { style: string; cells: string[][] }[]
}

let interpreter: Interpreter
let undoCap: () => void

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

async function run(code: string): Promise<string> {
  let output = ''
  const result = await runCode(interpreter, code, (text) => {
    output += text
  })
  expect(result.error, output).toBe('')
  expect(result.outcome).toBe('ok')
  return result.value
}

// Runs the code, then reads back the file it saved as /out/<name>; with
// KLEIA_SAMPLE_DIR set, writes it there as <sample>.
async function produce(code: string, name: string, sample: string): Promise<Uint8Array> {
  await run(code)
  const outputs = readOutputs(interpreter, [name], 50 * 1024 * 1024)
  const data = outputs.files.find((file) => file.name === name)?.data
  if (data === undefined) {
    throw new Error(`the code wrote no ${name}`)
  }
  const sampleDir = process.env['KLEIA_SAMPLE_DIR']
  if (sampleDir !== undefined && sampleDir !== '') {
    await mkdir(sampleDir, { recursive: true })
    await writeFile(`${sampleDir}/${sample}`, data)
  }
  return data
}

// Reloads a document with python-docx, from /in, as a change would.
async function reload(name: string, data: Uint8Array): Promise<Contents> {
  writeInputs(interpreter, [{ name, data }])
  const code = [
    'import docx, json',
    `document = docx.Document("/in/${name}")`,
    'json.dumps({',
    '  "paragraphs": [{',
    '    "style": paragraph.style.name, "text": paragraph.text,',
    '    "bold": [run.text for run in paragraph.runs if run.bold],',
    '    "italic": [run.text for run in paragraph.runs if run.italic],',
    '  } for paragraph in document.paragraphs],',
    '  "tables": [{',
    '    "style": table.style.name,',
    '    "cells": [[cell.text for cell in row.cells] for row in table.rows],',
    '  } for table in document.tables],',
    '})',
  ].join('\n')
  return JSON.parse(await run(code)) as Contents
}

function styleOf(contents: Contents, text: string): string | undefined {
  return contents.paragraphs.find((paragraph) => paragraph.text === text)?.style
}

const writeReport = [
  'import docx',
  'document = docx.Document()',
  'document.add_heading("Quarterly report", 0)',
  'document.add_heading("Sales", 1)',
  'intro = document.add_paragraph("Sales grew ")',
  'intro.add_run("twelve percent").bold = True',
  'intro.add_run(" over ")',
  'intro.add_run("the quarter").italic = True',
  'intro.add_run(".")',
  'document.add_heading("By region", 2)',
  'document.add_paragraph("North led", style="List Bullet")',
  'document.add_paragraph("South followed", style="List Bullet")',
  'document.add_paragraph("Open a shop", style="List Number")',
  'document.add_paragraph("Hire two people", style="List Number")',
  'table = document.add_table(rows=3, cols=3)',
  'table.style = "Table Grid"',
  'for row, values in zip(table.rows, [["Region", "Units", "Revenue"], ["North", "120", "4800"], ["South", "80", "3200"]]):',
  '    for cell, value in zip(row.cells, values):',
  '        cell.text = value',
  'for cell in table.rows[0].cells:',
  '    cell.paragraphs[0].runs[0].bold = True',
  'document.save("/out/report.docx")',
].join('\n')

const expectedCells = [
  ['Region', 'Units', 'Revenue'],
  ['North', '120', '4800'],
  ['South', '80', '3200'],
]

describe('a Word document written with python-docx', () => {
  let report: Uint8Array

  it('reads back with its built-in styles, its table and its emphasis', async () => {
    report = await produce(writeReport, 'report.docx', 'report.docx')
    // A .docx is a zip archive: "PK".
    expect(String.fromCharCode(report[0] ?? 0, report[1] ?? 0)).toBe('PK')
    const contents = await reload('report.docx', report)
    expect(styleOf(contents, 'Quarterly report')).toBe('Title')
    expect(styleOf(contents, 'Sales')).toBe('Heading 1')
    expect(styleOf(contents, 'By region')).toBe('Heading 2')
    expect(styleOf(contents, 'North led')).toBe('List Bullet')
    expect(styleOf(contents, 'South followed')).toBe('List Bullet')
    expect(styleOf(contents, 'Open a shop')).toBe('List Number')
    expect(styleOf(contents, 'Hire two people')).toBe('List Number')
    const intro = contents.paragraphs.find((paragraph) => paragraph.text.startsWith('Sales grew'))
    expect(intro).toMatchObject({
      style: 'Normal',
      text: 'Sales grew twelve percent over the quarter.',
      bold: ['twelve percent'],
      italic: ['the quarter'],
    })
    expect(contents.tables).toEqual([{ style: 'Table Grid', cells: expectedCells }])
  })

  it('takes a change from the file given under /in, and keeps the rest', async () => {
    writeInputs(interpreter, [{ name: 'report.docx', data: report }])
    const addSummary = [
      'import docx',
      'document = docx.Document("/in/report.docx")',
      'document.add_heading("Summary", 1)',
      'summary = document.add_paragraph("A ")',
      'summary.add_run("strong").bold = True',
      'summary.add_run(" quarter.")',
      'document.save("/out/report.docx")',
    ].join('\n')
    const changed = await produce(addSummary, 'report.docx', 'report-changed.docx')
    const contents = await reload('report.docx', changed)
    expect(styleOf(contents, 'Summary')).toBe('Heading 1')
    expect(contents.paragraphs.at(-1)).toMatchObject({ text: 'A strong quarter.', bold: ['strong'] })
    // What the change did not touch is still there.
    expect(styleOf(contents, 'Quarterly report')).toBe('Title')
    expect(styleOf(contents, 'By region')).toBe('Heading 2')
    expect(styleOf(contents, 'Open a shop')).toBe('List Number')
    expect(contents.tables).toEqual([{ style: 'Table Grid', cells: expectedCells }])
  })
})
