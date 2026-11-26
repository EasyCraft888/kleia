import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { DocumentsSection } from './DocumentsSection'

const api = vi.hoisted(() => {
  let release: () => void = () => undefined
  return {
    release: () => {
      release()
    },
    consentToModule: vi.fn(() => Promise.resolve()),
    setDocumentRoutes: vi.fn(
      () =>
        new Promise<void>((resolve) => {
          release = resolve
        }),
    ),
  }
})

vi.mock('../api/documents', () => ({
  DocumentModuleState: { DocumentModuleReady: 'ready' },
  getDocuments: () =>
    Promise.resolve({
      types: [
        { type: 'pdf', modules: ['kleia_toolkit', 'cloud'] },
        { type: 'image', modules: [] },
        { type: 'office', modules: [] },
        { type: 'ebook', modules: ['kleia_toolkit'] },
        { type: 'other', modules: [] },
      ],
      modules: [
        { id: 'kleia_toolkit', remote: false, state: 'ready', consented: false },
        { id: 'cloud', remote: true, state: 'ready', consented: false },
      ],
    }),
  consentToModule: api.consentToModule,
  setDocumentRoutes: api.setDocumentRoutes,
  resetDocumentRoutes: () => Promise.resolve(),
}))

it('offers the consent of a remote module listed without one, and records only the consent', async () => {
  render(<DocumentsSection />)
  const pdf = await screen.findByRole('list', { name: 'PDF' })
  const item = within(pdf).getAllByRole('listitem')[1]
  if (item === undefined) {
    throw new Error('no second module')
  }
  expect(within(item).getByText('Waiting for your consent')).toBeVisible()
  expect(within(within(pdf).getAllByRole('listitem')[0] ?? item).queryByText('Waiting for your consent')).toBeNull()
  await userEvent.click(within(item).getByRole('button', { name: 'Give consent to cloud' }))
  const dialog = screen.getByRole('dialog', { name: 'Documents leave this computer' })
  // E24-6: the attachments of the indexed emails are read by the same modules.
  expect(dialog).toHaveTextContent('The attachments of your indexed emails are sent too.')
  await userEvent.click(within(dialog).getByRole('button', { name: 'Give consent' }))
  await waitFor(() => {
    expect(api.consentToModule).toHaveBeenCalledWith('cloud')
  })
  expect(api.setDocumentRoutes).not.toHaveBeenCalled()
})

it('names the e-books type (ADR 0067)', async () => {
  render(<DocumentsSection />)
  const books = await screen.findByRole('list', { name: 'E-books' })
  expect(within(books).getAllByRole('listitem')).toHaveLength(1)
})

it('disables the controls while a change is saved', async () => {
  render(<DocumentsSection />)
  const pdf = await screen.findByRole('list', { name: 'PDF' })
  await userEvent.click(within(pdf).getByRole('button', { name: 'Remove Kleia toolkit' }))
  expect(within(pdf).getByRole('button', { name: 'Remove cloud' })).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Reset to defaults' })).toBeDisabled()
  api.release()
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Reset to defaults' })).toBeEnabled()
  })
})
