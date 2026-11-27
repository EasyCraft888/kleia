import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { ModuleView } from '../api/settings'
import { AccountsSection } from './AccountsSection'

const moduleOf = (id: string): ModuleView => ({
  id,
  schema: {},
  config: {},
  enabled: true,
  accountKinds: {},
  accounts: [{ id: 'nas', kind: 'carddav', config: {}, secrets: {} }],
})

async function removing(id: string): Promise<HTMLElement> {
  render(<AccountsSection module={moduleOf(id)} onChanged={() => undefined} />)
  await userEvent.click(screen.getByRole('button', { name: 'Remove' }))
  return screen.findByRole('alertdialog')
}

it('says what removing a contacts source does, in the words of the contacts module', async () => {
  const dialog = await removing('contacts')
  expect(within(dialog).getByText(/the contacts stay where they are/)).toBeVisible()
  expect(within(dialog).queryByText(/Messages of this account/)).toBeNull()
})

it('keeps the generic warning for a module without its own', async () => {
  const dialog = await removing('email')
  expect(within(dialog).getByText(/Messages of this account cited in your conversations/)).toBeVisible()
})
