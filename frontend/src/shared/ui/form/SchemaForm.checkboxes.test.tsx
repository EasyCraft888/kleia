import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SchemaForm } from './SchemaForm'

const schema = {
  type: 'object',
  properties: {
    days: { type: 'array', title: 'Days', items: { type: 'string', enum: ['mon', 'tue', 'wed'] } },
    free: { type: 'array', title: 'Free', items: { type: 'string' } },
  },
}

const form = (value: unknown, onChange: (v: unknown) => void = () => undefined, disabled = false) =>
  renderInLocale(<SchemaForm schema={schema} value={value} onChange={onChange} disabled={disabled} />, 'en')

describe('SchemaForm multi-select', () => {
  it('shows an array of enum values as checkboxes, a free array as tags', () => {
    form({})
    expect(screen.getByRole('group', { name: 'Days' })).toBeVisible()
    expect(screen.getAllByRole('checkbox')).toHaveLength(3)
    expect(screen.getByRole('textbox', { name: 'Free' })).toBeVisible()
  })

  it('checks the current values', () => {
    form({ days: ['tue'] })
    expect(screen.getByRole('checkbox', { name: 'tue' })).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'mon' })).not.toBeChecked()
  })

  it('unticks a value and keeps the schema order', async () => {
    const onChange = vi.fn()
    form({ days: ['wed', 'mon'] }, onChange)
    await userEvent.click(screen.getByRole('checkbox', { name: 'wed' }))
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ days: ['mon'] }))
  })

  it('is disabled with the form', () => {
    form({}, undefined, true)
    for (const box of screen.getAllByRole('checkbox')) {
      expect(box).toBeDisabled()
    }
  })
})
