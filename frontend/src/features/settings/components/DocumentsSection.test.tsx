import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { DocumentsSection } from './DocumentsSection'

const api = vi.hoisted(() => {
  let release: () => void = () => undefined
  return {
    release: () => {
      release()
    },
    view: { provider: '', remote: false, consented: false, types: ['pdf', 'scans'] },
    fails: false,
    setDocumentProvider: vi.fn(
      () =>
        new Promise<void>((resolve) => {
          release = resolve
        }),
    ),
  }
})

vi.mock('../api/documents', () => ({
  getDocuments: () =>
    // eslint-disable-next-line @typescript-eslint/prefer-promise-reject-errors -- a backend refusal is a code, not an Error
    api.fails ? Promise.reject({ code: 'settings.invalid', params: {} }) : Promise.resolve(api.view),
  consentToToolkit: () => Promise.resolve(),
  setDocumentProvider: api.setDocumentProvider,
}))

it('waits for the save in flight before taking another change, and shows an unknown type as it comes', async () => {
  api.fails = false
  render(<DocumentsSection />)
  expect(await screen.findByRole('status')).toHaveTextContent('The Kleia toolkit can read: PDF, scans.')
  const use = screen.getByRole('button', { name: 'Use the Kleia toolkit' })
  await userEvent.click(use)
  expect(api.setDocumentProvider).toHaveBeenCalledWith('kleia_toolkit')
  expect(use).toBeDisabled()
  api.release()
  await waitFor(() => {
    expect(use).toBeEnabled()
  })
})

it('shows the error of a section that cannot be read', async () => {
  api.fails = true
  render(<DocumentsSection />)
  expect(await screen.findByText(/invalid/i)).toBeVisible()
  expect(screen.queryByRole('status')).toBeNull()
})
