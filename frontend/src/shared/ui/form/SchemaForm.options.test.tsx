import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SchemaForm } from './SchemaForm'

// The web search module's provider choice (internal/modules/websearch).
const schema = {
  type: 'object',
  properties: { provider: { type: 'string', enum: ['tavily', 'searxng'], default: 'tavily' } },
}

const form = (locale: 'en' | 'fr', labelKey?: string) =>
  renderInLocale(
    <SchemaForm
      schema={schema}
      value={{ provider: 'searxng' }}
      onChange={() => undefined}
      {...(labelKey ? { labelKey } : {})}
    />,
    locale,
  )

describe('SchemaForm enum labels', () => {
  it('labels an enum value from the locale of a built-in module', () => {
    form('en', 'modules.websearch.fields')
    expect(screen.getByRole('combobox', { name: 'Search provider' })).toHaveTextContent('SearXNG (self-hosted)')
  })

  it('is translated', () => {
    form('fr', 'modules.websearch.fields')
    expect(screen.getByRole('combobox', { name: 'Moteur de recherche' })).toHaveTextContent('SearXNG (auto-hébergé)')
  })

  it('shows the raw value without a locale key', () => {
    form('en')
    expect(screen.getByRole('combobox')).toHaveTextContent('searxng')
  })
})
