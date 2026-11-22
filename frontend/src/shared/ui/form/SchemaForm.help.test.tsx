import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SchemaForm } from './SchemaForm'

// The imap_smtp kind's Sent copy settings (internal/modules/email/module.go).
const schema = {
  type: 'object',
  properties: {
    imap: {
      type: 'object',
      properties: { host: { type: 'string' }, sentMailbox: { type: 'string', minLength: 1, default: 'Sent' } },
    },
    smtp: {
      type: 'object',
      properties: { host: { type: 'string' }, savesSentCopy: { type: 'boolean', default: false } },
    },
  },
}

const form = (locale: 'en' | 'fr', labelKey?: string) =>
  renderInLocale(
    <SchemaForm schema={schema} value={{}} onChange={() => undefined} {...(labelKey ? { labelKey } : {})} />,
    locale,
  )

describe('SchemaForm field help', () => {
  it('shows the locale help of a built-in field under it, Gmail named', () => {
    form('en', 'modules.email.kinds.imap_smtp.fields')
    expect(screen.getByText('Sent folder', { selector: 'label' })).toBeVisible()
    expect(screen.getByText(/as Gmail does/)).toBeVisible()
    expect(screen.getByText(/the folder is never created/)).toBeVisible()
    // A field without a help key shows none.
    expect(document.querySelectorAll('[id$="__help"]')).toHaveLength(2)
  })

  it('describes the control by its help, its description and its errors', () => {
    form('en', 'modules.email.kinds.imap_smtp.fields')
    const control = screen.getByLabelText('Sent folder')
    const ids = (control.getAttribute('aria-describedby') ?? '').split(' ')
    expect(ids).toEqual([`${control.id}__help`, `${control.id}__error`])
    expect(document.getElementById(`${control.id}__help`)).toHaveTextContent(/the folder is never created/)
    // A field without help is described by its errors only.
    expect(screen.getAllByRole('textbox')[0]).toHaveAttribute('aria-describedby', 'root_imap_host__error')
  })

  it('describes a control by its schema description', () => {
    renderInLocale(
      <SchemaForm
        schema={{ type: 'object', properties: { note: { type: 'string', description: 'Shown under the field' } } }}
        value={{}}
        onChange={() => undefined}
      />,
      'en',
    )
    const control = screen.getByRole('textbox')
    expect(control).toHaveAttribute('aria-describedby', `${control.id}__description ${control.id}__error`)
    expect(document.getElementById(`${control.id}__description`)).toHaveTextContent('Shown under the field')
  })

  it('is translated', () => {
    form('fr', 'modules.email.kinds.imap_smtp.fields')
    expect(screen.getByText('Dossier des envoyés', { selector: 'label' })).toBeVisible()
    expect(screen.getByText(/comme Gmail/)).toBeVisible()
  })

  it('shows no help without a label key', () => {
    form('en')
    expect(document.querySelectorAll('[id$="__help"]')).toHaveLength(0)
  })
})
