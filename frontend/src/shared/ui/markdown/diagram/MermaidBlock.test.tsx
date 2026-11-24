import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MermaidBlock } from './MermaidBlock'

// jsdom has no layout: Mermaid cannot measure text. The drawing is mocked;
// its sanitising is tested in Markdown.test.tsx.
const drawing = vi.hoisted(() => ({ renderDiagram: vi.fn() }))
vi.mock('./render', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./render')>()),
  renderDiagram: drawing.renderDiagram,
}))

const SVG = '<svg viewBox="0 0 120 40"><rect width="120" height="40"/></svg>'

describe('MermaidBlock', () => {
  beforeEach(() => {
    drawing.renderDiagram.mockReset()
  })

  it('draws the diagram as an image, and shows its source on request', async () => {
    const user = userEvent.setup()
    drawing.renderDiagram.mockResolvedValue({ svg: SVG, width: 120 })
    render(<MermaidBlock source="graph TD; A-->B" complete />)
    const image = await screen.findByRole('img', { name: 'Diagram' })
    expect(image.getAttribute('src')).toMatch(/^data:image\/svg\+xml/)
    expect(image).toHaveStyle({ maxWidth: '120px' })
    await user.click(screen.getByRole('button', { name: 'Source' }))
    expect(screen.getByText('graph TD; A-->B')).toBeVisible()
    expect(screen.queryByRole('img', { name: 'Diagram' })).toBeNull()
  })

  it('copies the source and the SVG', async () => {
    const user = userEvent.setup()
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    drawing.renderDiagram.mockResolvedValue({ svg: SVG, width: undefined })
    render(<MermaidBlock source="graph TD; A-->B" complete />)
    await user.click(await screen.findByRole('button', { name: 'Copy as SVG' }))
    expect(writeText).toHaveBeenLastCalledWith(SVG)
    await user.click(screen.getByRole('button', { name: 'Copy diagram source' }))
    expect(writeText).toHaveBeenLastCalledWith('graph TD; A-->B')
  })

  it('falls back to its source when it cannot be drawn', async () => {
    drawing.renderDiagram.mockRejectedValue(new Error('Parse error'))
    render(<MermaidBlock source="graph ??" complete />)
    expect(await screen.findByText('This diagram could not be drawn: its source is shown instead.')).toBeVisible()
    expect(screen.getByText('graph ??')).toBeVisible()
  })

  it('waits for its fence to close before drawing', () => {
    render(<MermaidBlock source="graph TD; A-->" complete={false} />)
    expect(drawing.renderDiagram).not.toHaveBeenCalled()
    expect(screen.getByText('mermaid')).toBeVisible()
  })

  it('draws again in the dark theme', async () => {
    drawing.renderDiagram.mockResolvedValue({ svg: SVG, width: 120 })
    render(<MermaidBlock source="graph TD; A-->B" complete />)
    await screen.findByRole('img', { name: 'Diagram' })
    document.documentElement.classList.add('dark')
    await vi.waitFor(() => {
      expect(drawing.renderDiagram.mock.lastCall?.slice(0, 2)).toEqual(['graph TD; A-->B', true])
    })
    document.documentElement.classList.remove('dark')
  })

  it('names the image after the diagram title', async () => {
    drawing.renderDiagram.mockResolvedValue({ svg: SVG, width: 120, title: 'Release flow' })
    render(<MermaidBlock source="graph TD; A-->B" complete />)
    expect(await screen.findByRole('img', { name: 'Release flow' })).toBeVisible()
  })

  it('keeps the drawing while a changed source settles, and draws only the last one', async () => {
    drawing.renderDiagram.mockResolvedValue({ svg: SVG, width: 120 })
    const { rerender } = render(<MermaidBlock source="graph TD; A-->B" complete />)
    await screen.findByRole('img', { name: 'Diagram' })
    drawing.renderDiagram.mockClear()
    rerender(<MermaidBlock source="graph TD; A-->C" complete />)
    rerender(<MermaidBlock source="graph TD; A-->CD" complete />)
    // The previous drawing stays on screen, with no "Drawing…" in between.
    expect(screen.getByRole('img', { name: 'Diagram' })).toBeVisible()
    expect(screen.queryByRole('status')).toBeNull()
    await vi.waitFor(() => {
      expect(drawing.renderDiagram).toHaveBeenCalledTimes(1)
    })
    expect(drawing.renderDiagram.mock.lastCall?.[0]).toBe('graph TD; A-->CD')
  })
})
