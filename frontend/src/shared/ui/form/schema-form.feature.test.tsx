import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { FieldError } from './errors'
import { SchemaForm } from './SchemaForm'

const feature = await loadFeature('./schema-form.feature')

const schema = {
  type: 'object',
  required: ['host'],
  properties: {
    host: { type: 'string', title: 'Host' },
    retention: { type: 'integer', title: 'Retention', minimum: 1, maximum: 365 },
    verbose: { type: 'boolean', title: 'Verbose', description: 'Log every call' },
    mode: { type: 'string', title: 'Mode', enum: ['fast', 'safe'] },
    ignored: { type: 'array', title: 'Ignored images', items: { type: 'string' } },
    token: { type: 'string', title: 'Token', format: 'password' },
  },
}
const uiSchema = { retention: { 'ui:options': { unit: 'days' } } }

let last: unknown

function Harness({ errors = [], secrets = {} }: { errors?: FieldError[]; secrets?: Record<string, boolean> }) {
  const [value, setValue] = useState<unknown>({ host: 'unix:///var/run/docker.sock' })
  return (
    <SchemaForm
      schema={schema}
      uiSchema={uiSchema}
      value={value}
      errors={errors}
      secrets={secrets}
      onChange={(v) => {
        last = v
        setValue(v)
      }}
    />
  )
}

/** The row of a field: its label's grid row. */
function row(label: string): HTMLElement {
  const el = screen.getByText(label, { selector: 'label' }).closest('.grid')
  if (!(el instanceof HTMLElement)) {
    throw new Error(`no row for ${label}`)
  }
  return el
}

describeFeature(feature, ({ Background, Scenario }) => {
  Background(({ Given }) => {
    Given('the settings schema of the module "docker"', () => {
      last = undefined
    })
  })
  const typed = (label: string, hint: string) => {
    expect(row(label)).toHaveTextContent(hint)
  }
  const errorUnder = async (_ctx: unknown, text: string, label: string) => {
    await waitFor(() => {
      expect(row(label)).toHaveTextContent(text)
    })
  }
  const type = async (_ctx: unknown, text: string, label: string) => {
    const input = screen.getByLabelText(label)
    await userEvent.clear(input)
    await userEvent.type(input, text)
  }

  Scenario('each field type has its control and its type hint', ({ When, Then, And }) => {
    When('the form is shown', () => {
      render(<Harness />)
    })
    Then('the field {string} is a text field typed {string}', (_ctx, label: string, hint: string) => {
      expect(screen.getByLabelText(label)).toHaveAttribute('type', 'text')
      typed(label, hint)
    })
    And('the field {string} is a number field typed {string}', (_ctx, label: string, hint: string) => {
      expect(screen.getByLabelText(label)).toHaveAttribute('type', 'number')
      typed(label, hint)
    })
    And('the field {string} is a switch typed {string}', (_ctx, label: string, hint: string) => {
      expect(screen.getByRole('switch', { name: label })).toBeVisible()
      typed(label, hint)
    })
    And('the field {string} is a choice typed {string}', (_ctx, label: string, hint: string) => {
      expect(screen.getByRole('combobox', { name: label })).toBeVisible()
      typed(label, hint)
    })
    And('the field {string} is a tag list typed {string}', (_ctx, label: string, hint: string) => {
      expect(screen.getByLabelText(label)).toHaveAttribute('placeholder', 'Add…')
      typed(label, hint)
    })
    And('the field {string} is a secret typed {string}', (_ctx, label: string, hint: string) => {
      expect(screen.getByLabelText(label)).toHaveAttribute('type', 'password')
      typed(label, hint)
    })
  })

  Scenario('ajv validates the field as the user types', ({ When, And, Then }) => {
    When('the form is shown', () => {
      render(<Harness />)
    })
    And('I type {string} in {string}', type)
    Then('the error {string} is shown under {string}', errorUnder)
  })

  Scenario('the backend errors are shown under their fields', ({ When, Then }) => {
    When(
      'the form is shown with the backend error {string} on {string} with the limit {int}',
      (_ctx, keyword: string, path: string, limit: number) => {
        render(<Harness errors={[{ instancePath: path, keyword, params: { limit: String(limit) } }]} />)
      },
    )
    Then('the error {string} is shown under {string}', errorUnder)
  })

  Scenario('a stored secret is masked and can be replaced', ({ When, Then }) => {
    When('the form is shown with the token stored in the keychain', () => {
      render(<Harness secrets={{ '/token': true }} />)
    })
    Then(
      'the field {string} shows {string} and a {string} button',
      (_ctx, label: string, text: string, button: string) => {
        expect(row(label)).toHaveTextContent(text)
        expect(screen.getByRole('button', { name: button })).toBeVisible()
      },
    )
  })

  Scenario('add a pattern to the list', ({ When, And, Then }) => {
    When('the form is shown', () => {
      render(<Harness />)
    })
    And('I add {string} to {string}', async (_ctx, value: string, label: string) => {
      await userEvent.type(screen.getByLabelText(label), `${value}{Enter}`)
    })
    Then('the value of "ignored" is ["postgres:*"]', async () => {
      await waitFor(() => {
        expect((last as { ignored?: string[] }).ignored).toEqual(['postgres:*'])
      })
    })
  })

  Scenario('the errors are translated', ({ When, And, Then }) => {
    When('the form is shown in {string}', () => {
      renderInLocale(<Harness />, 'fr')
    })
    And('I type {string} in {string}', type)
    Then('the error {string} is shown under {string}', errorUnder)
  })
})
