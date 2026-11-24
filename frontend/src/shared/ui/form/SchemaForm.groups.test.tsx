import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SchemaForm } from './SchemaForm'

const schema = {
  type: 'object',
  properties: {
    guests: {
      type: 'array',
      title: 'Guests',
      minItems: 1,
      maxItems: 2,
      items: { type: 'object', required: ['name'], properties: { name: { type: 'string', title: 'Name' } } },
    },
    parking: { type: 'boolean', title: 'Parking' },
  },
  allOf: [
    {
      if: { properties: { parking: { const: true } }, required: ['parking'] },
      then: { properties: { plate: { type: 'string', title: 'Plate' }, spots: { type: 'integer', title: 'Spots' } } },
    },
  ],
}

let last: unknown
function Harness({ initial, disabled = false }: { initial: unknown; disabled?: boolean }) {
  const [value, setValue] = useState<unknown>(initial)
  return (
    <SchemaForm
      schema={schema}
      value={value}
      disabled={disabled}
      onChange={(v) => {
        last = v
        setValue(v)
      }}
    />
  )
}

describe('SchemaForm repeated groups', () => {
  it('adds and removes items, numbered', async () => {
    renderInLocale(<Harness initial={{ guests: [{ name: 'Ann' }] }} />, 'en')
    const group = screen.getByRole('group', { name: 'Guests' })
    expect(within(group).getByRole('region', { name: 'Item 1' })).toBeVisible()
    await userEvent.click(within(group).getByRole('button', { name: 'Add' }))
    const second = within(group).getByRole('region', { name: 'Item 2' })
    await userEvent.type(within(second).getByRole('textbox', { name: 'Name' }), 'Bob')
    expect(last).toMatchObject({ guests: [{ name: 'Ann' }, { name: 'Bob' }] })
    // maxItems reached: no more "Add".
    expect(within(group).queryByRole('button', { name: 'Add' })).toBeNull()
    await userEvent.click(within(group).getByRole('button', { name: 'Remove item 1' }))
    expect(last).toMatchObject({ guests: [{ name: 'Bob' }] })
  })

  it('is translated', () => {
    renderInLocale(<Harness initial={{ guests: [{ name: 'Ann' }] }} />, 'fr')
    expect(screen.getByRole('region', { name: 'Élément 1' })).toBeVisible()
    expect(screen.getByRole('button', { name: "Retirer l'élément 1" })).toBeVisible()
  })

  it('cannot change a disabled form', () => {
    renderInLocale(<Harness initial={{ guests: [{ name: 'Ann' }] }} disabled />, 'en')
    expect(screen.getByRole('button', { name: 'Remove item 1' })).toBeDisabled()
  })
})

describe('SchemaForm conditional fields', () => {
  it('shows the fields of a condition only while it holds', async () => {
    renderInLocale(<Harness initial={{ guests: [{ name: 'Ann' }] }} />, 'en')
    expect(screen.queryByRole('textbox', { name: 'Plate' })).toBeNull()
    await userEvent.click(screen.getByRole('switch', { name: 'Parking' }))
    expect(await screen.findByRole('textbox', { name: 'Plate' })).toBeVisible()
    // A number of a branch gets the number widget, like any other.
    expect(screen.getByRole('spinbutton', { name: 'Spots' })).toBeVisible()
    await userEvent.click(screen.getByRole('switch', { name: 'Parking' }))
    await waitFor(() => {
      expect(screen.queryByRole('textbox', { name: 'Plate' })).toBeNull()
    })
  })
})
