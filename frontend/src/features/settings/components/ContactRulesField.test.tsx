import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { KnowledgeContactLabelView, KnowledgeContactPickView } from '../api/knowledge'
import { ContactRulesField } from './ContactRulesField'

const api = vi.hoisted(() => ({
  contactLabels: vi.fn((): Promise<KnowledgeContactLabelView[]> => Promise.resolve([])),
  lookupContacts: vi.fn((): Promise<KnowledgeContactPickView[]> => Promise.resolve([])),
}))

vi.mock('../api/knowledge', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const RULES = [
  { dimension: 'contact', value: 'people.s:ana' },
  { dimension: 'contact', value: 'people.s:gone' },
  { dimension: 'contact_group', value: 'other.s:fam' },
]

beforeEach(() => {
  api.contactLabels.mockReset()
  api.lookupContacts.mockReset()
  api.lookupContacts.mockResolvedValue([])
})

afterEach(() => {
  vi.useRealTimers()
})

const field = () => render(<ContactRulesField label="Contacts to include" rules={RULES} onChange={() => undefined} />)

it('shows a neutral text while the labels are read, never "not found"', () => {
  api.contactLabels.mockReturnValue(new Promise(() => undefined))
  field()
  expect(screen.getAllByText('Reading the contact…')).toHaveLength(3)
  expect(screen.queryByText('Contact or group not found')).toBeNull()
})

it('says "not found" only of a rule known gone, and keeps a rule whose account cannot be read neutral', async () => {
  api.contactLabels.mockResolvedValue([
    { name: 'Ana Lima', status: 'found' },
    { name: '', status: 'gone' },
    { name: '', status: 'unreadable' },
  ])
  field()
  expect(await screen.findByText('Ana Lima')).toBeVisible()
  expect(screen.getAllByText('Contact or group not found')).toHaveLength(1)
  expect(screen.getByText('Contact or group (its account can’t be read right now)')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Remove Contact or group (its account can’t be read right now)' }),
  ).toBeVisible()
})

it('keeps the neutral text when the labels cannot be read at all', async () => {
  api.contactLabels.mockRejectedValue(new Error('offline'))
  field()
  await act(async () => {
    await Promise.resolve()
  })
  expect(screen.getAllByText('Reading the contact…')).toHaveLength(3)
  expect(screen.queryByText('Contact or group not found')).toBeNull()
})

it('looks contacts up once typing pauses, from two characters', async () => {
  vi.useFakeTimers()
  api.contactLabels.mockResolvedValue([])
  api.lookupContacts.mockResolvedValue([
    { kind: 'contact', ref: 'people.s:bob', name: 'Bruno Diaz', account: 'people', addresses: [] },
  ])
  field()
  const box = screen.getByRole('textbox', { name: 'Contacts to include' })
  fireEvent.change(box, { target: { value: 'b' } })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(300)
  })
  expect(api.lookupContacts).not.toHaveBeenCalled()
  fireEvent.change(box, { target: { value: 'br' } })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(100)
  })
  fireEvent.change(box, { target: { value: 'bru' } })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(249)
  })
  expect(api.lookupContacts).not.toHaveBeenCalled()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(1)
  })
  expect(api.lookupContacts).toHaveBeenCalledTimes(1)
  expect(api.lookupContacts).toHaveBeenCalledWith('bru')
  expect(screen.getByRole('button', { name: /^Bruno Diaz · no address$/ })).toBeVisible()
})
