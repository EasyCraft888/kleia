import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { ToolkitSection } from './ToolkitSection'

// The key field of the Kleia toolkit section (E45-2): a key saved over the
// one already saved for the same address leaves the field, which keeps the
// section mounted (the address, the trust and hasKey do not change).

const api = vi.hoisted(() => ({
  setToolkit: vi.fn<(choice: unknown) => Promise<void>>(() => Promise.resolve()),
  refuse: false,
}))

vi.mock('../api/toolkit', () => ({
  getToolkit: () =>
    Promise.resolve({
      url: 'https://toolkit.example.com',
      defaultURL: 'http://127.0.0.1:8765',
      trusted: true,
      remote: false,
      capabilities: [],
      hasKey: true,
    }),
  toolkitHealth: () => Promise.resolve({ state: 'ready' }),
  setToolkit: (choice: unknown) =>
    api.refuse
      ? Promise.reject(
          new Error('settings.keychain_unavailable', { cause: { code: 'settings.keychain_unavailable', params: {} } }),
        )
      : api.setToolkit(choice),
}))

async function typeKey(key: string) {
  render(<ToolkitSection />)
  const field = await screen.findByLabelText('API key')
  await userEvent.type(field, key)
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
  return field
}

it('empties the key field and disables Save once a key replacing the saved one is saved', async () => {
  const field = await typeKey('new-gateway-key')
  await waitFor(() => {
    expect(field).toHaveValue('')
  })
  expect(api.setToolkit).toHaveBeenCalledWith({
    url: 'https://toolkit.example.com',
    trusted: true,
    consent: false,
    apiKey: 'new-gateway-key',
  })
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
})

it('keeps the typed key when the save is refused', async () => {
  api.refuse = true
  const field = await typeKey('new-gateway-key')
  await screen.findByText('The system keychain refused the key.')
  expect(field).toHaveValue('new-gateway-key')
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
})
