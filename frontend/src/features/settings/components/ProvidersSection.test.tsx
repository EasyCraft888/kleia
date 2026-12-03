import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import type { ProviderTestView, ProviderView } from '../api/settings'
import { ProvidersSection } from './ProvidersSection'

// Saving a key tests it (F1-4), which may take the listing's whole timeout:
// meanwhile the card says it is testing and the key cannot be saved again.

const anthropic: ProviderView = {
  id: 'anthropic',
  kind: 'anthropic',
  local: false,
  models: [],
  configured: false,
  keyRequired: true,
}

it('shows the card testing and holds the key form while a key is saved', async () => {
  let answer: (test: ProviderTestView | undefined) => void = () => undefined
  const onSaveKey = vi.fn(
    () =>
      new Promise<ProviderTestView | undefined>((resolve) => {
        answer = resolve
      }),
  )
  render(
    <ProvidersSection
      providers={[anthropic]}
      models={[]}
      defaultModel=""
      onDefaultModel={vi.fn()}
      onSaveKey={onSaveKey}
      onRemoveKey={vi.fn(() => Promise.resolve(true))}
      onTest={vi.fn(() => Promise.resolve(true))}
      onSaveModels={vi.fn(() => Promise.resolve(true))}
      onSaveAddress={vi.fn(() => Promise.resolve(true))}
    />,
  )
  const card = screen.getByRole('region', { name: 'Anthropic' })
  await userEvent.type(within(card).getByLabelText('API key of Anthropic'), 'sk-ant-api03-7f3a')
  const save = within(card).getByRole('button', { name: 'Save to keychain' })
  await userEvent.click(save)

  expect(onSaveKey).toHaveBeenCalledWith('anthropic', 'sk-ant-api03-7f3a')
  expect(save).toBeDisabled()
  expect(within(card).getByText('Testing…')).toBeVisible()
  expect(within(card).getByRole('button', { name: 'Test' })).toBeDisabled()

  // A failed save leaves the key in the field, to be saved again.
  answer(undefined)
  expect(await within(card).findByText('Not configured')).toBeVisible()
  expect(save).toBeEnabled()
  expect(within(card).queryByText('Testing…')).toBeNull()
})
