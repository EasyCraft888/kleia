/// <reference types="node" />
// A PowerPoint presentation as the model is taught to write it (ADR 0088,
// "The Office kinds"), on the real Pyodide files of public/pyodide:
// python-pptx writes it under /out with the snippets code.run's description
// gives (internal/modules/coderun/presentation.go), every slide on a layout
// of the template, every shape in a placeholder, a native chart and a table
// inserted into content placeholders; it reads back that way. Then a deck
// built on a .potx template, and a change round trip. With KLEIA_SAMPLE_DIR
// set, the files produced are written there, to be opened in PowerPoint,
// Keynote or LibreOffice; demo.pptx is also kept as
// internal/domain/artifact/testdata/demo.pptx, which Kleia's check passes.
import { mkdir, writeFile } from 'node:fs/promises'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { bootPyodide } from '../../../test/pyodide'
import { readOutputs, runCode, writeInputs, type Interpreter } from './model/interpreter.js'

interface Shape {
  name: string
  placeholder: boolean
  idx: number | null
  autoSize: string | null
  text: string
  chart: string | null
  chartPart: string | null
  cells: string[][] | null
}

interface Slide {
  layout: string
  shapes: Shape[]
}

let interpreter: Interpreter
let undoCap: () => void

beforeAll(async () => {
  const booted = await bootPyodide()
  interpreter = booted.interpreter
  undoCap = booted.undoCap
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

// Reloads a deck with python-pptx, from /in, as a change would.
async function reload(name: string, data: Uint8Array): Promise<Slide[]> {
  writeInputs(interpreter, [{ name, data }])
  const code = [
    'import json',
    'from pptx import Presentation',
    `prs = Presentation("/in/${name}")`,
    'def describe(shape):',
    '    frame = shape.text_frame if shape.has_text_frame else None',
    '    return {',
    '        "name": shape.name, "placeholder": shape.is_placeholder,',
    '        "idx": shape.placeholder_format.idx if shape.is_placeholder else None,',
    '        "autoSize": str(frame.auto_size) if frame is not None else None,',
    '        "text": frame.text if frame is not None else "",',
    '        "chart": str(shape.chart.chart_type) if getattr(shape, "has_chart", False) else None,',
    '        "chartPart": shape.chart_part.content_type if getattr(shape, "has_chart", False) else None,',
    '        "cells": [[cell.text for cell in row.cells] for row in shape.table.rows] if getattr(shape, "has_table", False) else None,',
    '    }',
    'json.dumps([{"layout": slide.slide_layout.name, "shapes": [describe(shape) for shape in slide.shapes]} for slide in prs.slides])',
  ].join('\n')
  return JSON.parse(await run(code)) as Slide[]
}

// The helpers of the model's code, as code.run's description teaches them.
const helpers = [
  'from pptx import Presentation',
  'from pptx.chart.data import CategoryChartData',
  'from pptx.enum.chart import XL_CHART_TYPE',
  'from pptx.enum.text import MSO_AUTO_SIZE',
  'from pptx.shapes.placeholder import ChartPlaceholder, TablePlaceholder',
  '',
  'def new_slide(prs, name):',
  '    layout = next(item for item in prs.slide_layouts if item.name == name)',
  '    return prs.slides.add_slide(layout)',
  '',
  'def fill(placeholder, lines):',
  '    frame = placeholder.text_frame',
  '    frame.auto_size = MSO_AUTO_SIZE.NONE',
  '    for index, (level, text) in enumerate(lines):',
  '        paragraph = frame.paragraphs[0] if index == 0 else frame.add_paragraph()',
  '        paragraph.text = text',
  '        paragraph.level = level',
  '',
  'def titled(prs, layout, title):',
  '    slide = new_slide(prs, layout)',
  '    fill(slide.shapes.title, [(0, title)])',
  '    return slide',
  '',
  'def chart(placeholder, chart_type, categories, series):',
  '    data = CategoryChartData()',
  '    data.categories = categories',
  '    for name, values in series:',
  '        data.add_series(name, values)',
  '    ChartPlaceholder(placeholder._element, placeholder._parent).insert_chart(chart_type, data)',
  '',
  'def table(placeholder, rows):',
  '    grid = TablePlaceholder(placeholder._element, placeholder._parent).insert_table(len(rows), len(rows[0])).table',
  '    for row_index, row in enumerate(rows):',
  '        for column_index, value in enumerate(row):',
  '            grid.cell(row_index, column_index).text = value',
].join('\n')

// A quarterly business review of ten slides on python-pptx's default
// template.
const writeReview = [
  helpers,
  'prs = Presentation()',
  'slide = titled(prs, "Title Slide", "Q3 2026 business review")',
  'fill(slide.placeholders[1], [(0, "Northwind Trading, October 2026")])',
  'slide = titled(prs, "Title and Content", "Agenda")',
  'fill(slide.placeholders[1], [(0, "Highlights"), (0, "Revenue"), (0, "Regions"), (0, "Outlook"), (0, "Next steps")])',
  'slide = titled(prs, "Title and Content", "Highlights")',
  'fill(slide.placeholders[1], [(0, "Revenue up 12%"), (1, "Driven by the new offer"), (0, "Two new key clients"), (1, "Both in the north"), (0, "Margin stable at 31%")])',
  'slide = titled(prs, "Title and Content", "Revenue by quarter")',
  'chart(slide.placeholders[1], XL_CHART_TYPE.COLUMN_CLUSTERED, ["Q4 2025", "Q1 2026", "Q2 2026", "Q3 2026"], [("Revenue (k€)", (812, 845, 901, 1009))])',
  'slide = titled(prs, "Title and Content", "Revenue by region")',
  'table(slide.placeholders[1], [["Region", "Q2", "Q3", "Change"], ["North", "352", "418", "+19%"], ["South", "287", "301", "+5%"], ["East", "158", "172", "+9%"], ["West", "104", "118", "+13%"]])',
  'slide = titled(prs, "Two Content", "Wins and misses")',
  'fill(slide.placeholders[1], [(0, "Two key clients"), (0, "New offer adopted")])',
  'fill(slide.placeholders[2], [(0, "South is slow"), (0, "Hiring is late")])',
  'slide = titled(prs, "Title and Content", "Active customers")',
  'chart(slide.placeholders[1], XL_CHART_TYPE.LINE_MARKERS, ["Jul", "Aug", "Sep"], [("2025", (410, 395, 432)), ("2026", (468, 455, 497))])',
  'slide = titled(prs, "Section Header", "Outlook")',
  'fill(slide.placeholders[1], [(0, "The fourth quarter and the year ahead")])',
  'slide = titled(prs, "Comparison", "Plan versus actual")',
  'fill(slide.placeholders[1], [(0, "Plan")])',
  'fill(slide.placeholders[2], [(0, "Revenue 980 k€"), (0, "Margin 30%")])',
  'fill(slide.placeholders[3], [(0, "Actual")])',
  'fill(slide.placeholders[4], [(0, "Revenue 1,009 k€"), (0, "Margin 31%")])',
  'slide = titled(prs, "Title and Content", "Next steps")',
  'fill(slide.placeholders[1], [(0, "Hire two engineers"), (0, "Open the Lyon office"), (0, "Launch the south campaign")])',
  'prs.save("/out/demo.pptx")',
].join('\n')

const chartPart = 'application/vnd.openxmlformats-officedocument.drawingml.chart+xml'

describe('a PowerPoint presentation written with python-pptx', () => {
  let review: Uint8Array

  it('keeps every slide to a layout of the template, its chart native and its table', async () => {
    review = await produce(writeReview, 'demo.pptx', 'demo.pptx')
    // A .pptx is a zip archive: "PK".
    expect(String.fromCharCode(review[0] ?? 0, review[1] ?? 0)).toBe('PK')
    const slides = await reload('demo.pptx', review)
    expect(slides.map((slide) => slide.layout)).toEqual([
      'Title Slide',
      'Title and Content',
      'Title and Content',
      'Title and Content',
      'Title and Content',
      'Two Content',
      'Title and Content',
      'Section Header',
      'Comparison',
      'Title and Content',
    ])
    // No free shape: every shape fills a placeholder; every text placeholder
    // keeps its size (no autofit).
    for (const shape of slides.flatMap((slide) => slide.shapes)) {
      expect(shape.placeholder, shape.name).toBe(true)
      if (shape.autoSize !== null) {
        expect(shape.autoSize, shape.name).toBe('NONE (0)')
      }
    }
    expect(slides[2]?.shapes[1]?.text).toBe(
      'Revenue up 12%\nDriven by the new offer\nTwo new key clients\nBoth in the north\nMargin stable at 31%',
    )
    // The charts were inserted into the content placeholder (idx 1).
    expect(slides[3]?.shapes[1]).toMatchObject({ idx: 1, chart: 'COLUMN_CLUSTERED (51)', chartPart })
    expect(slides[6]?.shapes[1]).toMatchObject({ idx: 1, chart: 'LINE_MARKERS (65)', chartPart })
    expect(slides[4]?.shapes[1]).toMatchObject({ idx: 1 })
    expect(slides[4]?.shapes[1]?.cells?.[0]).toEqual(['Region', 'Q2', 'Q3', 'Change'])
    expect(slides[4]?.shapes[1]?.cells?.[4]).toEqual(['West', '104', '118', '+13%'])
    expect(slides[5]?.shapes.map((shape) => shape.text)).toEqual([
      'Wins and misses',
      'Two key clients\nNew offer adopted',
      'South is slow\nHiring is late',
    ])
  })

  it('builds a deck on a .potx template, its sample slides deleted', async () => {
    // A template as PowerPoint saves it: a sample slide, the main part
    // typed as a template.
    const makeTemplate = [
      'import io, zipfile',
      'from pptx import Presentation',
      'prs = Presentation()',
      'sample = prs.slides.add_slide(prs.slide_layouts[0])',
      'sample.shapes.title.text = "Sample slide"',
      'buffer = io.BytesIO()',
      'prs.save(buffer)',
      'source = zipfile.ZipFile(io.BytesIO(buffer.getvalue()))',
      'with zipfile.ZipFile("/out/brand.potx", "w", zipfile.ZIP_DEFLATED) as target:',
      '    for item in source.infolist():',
      '        data = source.read(item.filename)',
      '        if item.filename == "[Content_Types].xml":',
      '            data = data.replace(b"presentationml.presentation.main+xml", b"presentationml.template.main+xml")',
      '        target.writestr(item, data)',
    ].join('\n')
    const template = await produce(makeTemplate, 'brand.potx', 'brand.potx')
    writeInputs(interpreter, [{ name: 'brand.potx', data: template }])
    // The guide's snippets: open the .potx through its bytes, delete the
    // sample slides, add the deck's own.
    const onTemplate = [
      helpers,
      'import io, zipfile',
      'source = zipfile.ZipFile("/in/brand.potx"); buffer = io.BytesIO(); target = zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED)',
      'for item in source.infolist(): data = source.read(item.filename); data = data.replace(b"presentationml.template.main+xml", b"presentationml.presentation.main+xml") if item.filename == "[Content_Types].xml" else data; target.writestr(item, data)',
      'target.close(); prs = Presentation(io.BytesIO(buffer.getvalue()))',
      'for slide_id in list(prs.slides._sldIdLst): prs.part.drop_rel(slide_id.rId); prs.slides._sldIdLst.remove(slide_id)',
      'slide = titled(prs, "Title Slide", "Brand review")',
      'fill(slide.placeholders[1], [(0, "On the user\'s template")])',
      'slide = titled(prs, "Title and Content", "Revenue by region")',
      'table(slide.placeholders[1], [["Region", "Q3"], ["North", "418"], ["South", "301"]])',
      'prs.save("/out/branded.pptx")',
    ].join('\n')
    const branded = await produce(onTemplate, 'branded.pptx', 'from-template.pptx')
    const slides = await reload('branded.pptx', branded)
    expect(slides.map((slide) => slide.layout)).toEqual(['Title Slide', 'Title and Content'])
    expect(slides[0]?.shapes.map((shape) => shape.text)).toEqual(['Brand review', "On the user's template"])
    expect(slides[1]?.shapes[1]?.cells).toEqual([
      ['Region', 'Q3'],
      ['North', '418'],
      ['South', '301'],
    ])
    // Saved as a presentation, not as a template.
    writeInputs(interpreter, [{ name: 'branded.pptx', data: branded }])
    const contentTypes = await run(
      'import zipfile\nzipfile.ZipFile("/in/branded.pptx").read("[Content_Types].xml").decode()',
    )
    expect(contentTypes).toContain('presentationml.presentation.main+xml')
    expect(contentTypes).not.toContain('presentationml.template.main+xml')
  })

  it('takes a change from the file given under /in, and keeps the rest', async () => {
    writeInputs(interpreter, [{ name: 'demo.pptx', data: review }])
    const addAppendix = [
      helpers,
      'prs = Presentation("/in/demo.pptx")',
      'slide = titled(prs, "Title and Content", "Appendix")',
      'fill(slide.placeholders[1], [(0, "Figures are in thousands of euros")])',
      'prs.save("/out/demo.pptx")',
    ].join('\n')
    const changed = await produce(addAppendix, 'demo.pptx', 'demo-changed.pptx')
    const slides = await reload('demo.pptx', changed)
    expect(slides).toHaveLength(11)
    expect(slides[10]?.shapes.map((shape) => shape.text)).toEqual(['Appendix', 'Figures are in thousands of euros'])
    // What the change did not touch is still there.
    expect(slides[3]?.shapes[1]).toMatchObject({ chart: 'COLUMN_CLUSTERED (51)', chartPart })
    expect(slides[4]?.shapes[1]?.cells?.[1]).toEqual(['North', '352', '418', '+19%'])
  })
})
