import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SchemaForm } from './SchemaForm'

// The web search module's provider choice (internal/modules/websearch).
const schema = {
  type: 'object',
  properties: { provider: { type: 'string', enum: ['brave', 'tavily'], default: 'brave' } },
}

const form = (locale: 'en' | 'fr', labelKey?: string) =>
  renderInLocale(
    <SchemaForm
      schema={schema}
      value={{ provider: 'tavily' }}
      onChange={() => undefined}
      {...(labelKey ? { labelKey } : {})}
    />,
    locale,
  )

describe('SchemaForm enum labels', () => {
  it('labels an enum value from the locale of a built-in module', () => {
    form('en', 'modules.websearch.fields')
    expect(screen.getByRole('combobox', { name: 'Search provider' })).toHaveTextContent('Tavily')
  })

  it('is translated', () => {
    form('fr', 'modules.websearch.fields')
    expect(screen.getByRole('combobox', { name: 'Moteur de recherche' })).toHaveTextContent('Tavily')
  })

  it('shows the raw value without a locale key', () => {
    form('en')
    expect(screen.getByRole('combobox')).toHaveTextContent('tavily')
  })
})
