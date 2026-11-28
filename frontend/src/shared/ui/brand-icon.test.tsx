import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { accountKindBrand, BrandIcon, mcpServerBrand, providerBrand, ProviderName } from './brand-icon'

describe('providerBrand', () => {
  it('knows the LLM providers', () => {
    for (const id of ['anthropic', 'openai', 'openrouter', 'lmstudio', 'ollama']) {
      expect(providerBrand(id)).toBe(id)
    }
  })

  it('has no logo for an unknown provider nor for an email brand', () => {
    expect(providerBrand('custom')).toBeUndefined()
    expect(providerBrand('gmail')).toBeUndefined()
    expect(providerBrand('github')).toBeUndefined()
    expect(providerBrand('toString')).toBeUndefined()
  })
})

describe('mcpServerBrand', () => {
  it('knows the branded servers of the MCP catalog', () => {
    for (const id of [
      'notion',
      'github',
      'linear',
      'hubspot',
      'airtable',
      'stripe',
      'atlassian',
      'clickup',
      'asana',
      'miro',
      'calendly',
      'intercom',
      'paypal',
      'n8n',
      'slack',
    ]) {
      expect(mcpServerBrand(id)).toBe(id)
    }
  })

  it('has no logo for a server without a brand nor for another brand', () => {
    expect(mcpServerBrand('notion_local')).toBe('notion')
    expect(mcpServerBrand('time')).toBeUndefined()
    expect(mcpServerBrand('custom')).toBeUndefined()
    expect(mcpServerBrand('anthropic')).toBeUndefined()
    expect(mcpServerBrand('toString')).toBeUndefined()
  })
})

describe('accountKindBrand', () => {
  it('maps the email account kinds', () => {
    expect(accountKindBrand('gmail')).toBe('gmail')
    expect(accountKindBrand('outlook')).toBe('outlook')
    expect(accountKindBrand('outlook_classic')).toBe('outlook')
    expect(accountKindBrand('apple_mail')).toBe('appleMail')
  })

  it('has no logo for the generic IMAP kind', () => {
    expect(accountKindBrand('imap_smtp')).toBeUndefined()
    expect(accountKindBrand('constructor')).toBeUndefined()
  })
})

describe('BrandIcon', () => {
  it('paints a black mark with the text colour', () => {
    const { container } = render(<BrandIcon brand="openai" />)
    const icon = container.querySelector('[data-brand="openai"]')
    expect(icon?.tagName).toBe('SPAN')
    expect(icon).toHaveAttribute('aria-hidden')
    expect(icon).toHaveClass('bg-current')
  })

  it("paints a one-colour mark with its brand's colour", () => {
    const { container } = render(<BrandIcon brand="hubspot" />)
    const icon = container.querySelector<HTMLElement>('[data-brand="hubspot"]')
    expect(icon?.tagName).toBe('SPAN')
    expect(icon).not.toHaveClass('bg-current')
    expect(icon?.style.backgroundColor).toBe('rgb(255, 122, 89)')
  })

  it('shows the full-colour logo of a provider', () => {
    const { container } = render(<BrandIcon brand="anthropic" />)
    expect(container.querySelector('[data-brand="anthropic"]')?.tagName).toBe('IMG')
  })

  it('keeps the colours of a coloured mark', () => {
    const { container } = render(<BrandIcon brand="gmail" />)
    const icon = container.querySelector('[data-brand="gmail"]')
    expect(icon?.tagName).toBe('IMG')
    expect(icon).toHaveAttribute('alt', '')
    expect(icon).toHaveAttribute('aria-hidden')
  })
})

describe('ProviderName', () => {
  it('shows the logo before the display name', () => {
    const { container } = render(<ProviderName id="lmstudio" />)
    expect(screen.getByText('LM Studio')).toBeInTheDocument()
    expect(container.querySelector('[data-brand="lmstudio"]')).not.toBeNull()
  })

  it('shows only the id of an unknown provider', () => {
    const { container } = render(<ProviderName id="custom" />)
    expect(screen.getByText('custom')).toBeInTheDocument()
    expect(container.querySelector('[data-brand]')).toBeNull()
  })
})
